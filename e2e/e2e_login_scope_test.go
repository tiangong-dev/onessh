package e2e

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"onessh/internal/domain"
	"onessh/internal/store"
)

func TestCLILoginIsolationAndScope(t *testing.T) {
	if testing.Short() {
		t.Skip("skip e2e in short mode")
	}
	requireScript(t)
	base := shortTempDir(t)
	data := filepath.Join(base, "data")
	socket := filepath.Join(base, "agent.sock")
	master := "Fixture-master-only"
	capability := "fixture-login-scope"
	bootstrapStoreWithHost(t, data, socket, capability, master)
	defer func() {
		_, _ = runOnessh(base, "--agent-socket", socket, "--agent-capability", capability, "agent", "stop")
	}()
	prefix := []string{"--data", data, "--agent-socket", socket, "--agent-capability", capability}
	run := func(args ...string) (string, error) {
		return runOnessh(base, append(append([]string{}, prefix...), args...)...)
	}
	tty := func(input string, args ...string) string {
		t.Helper()
		outPath := filepath.Join(base, "operation.out")
		command := shellCommand(builtBinaryPath, append(append([]string{}, prefix...), args...)...) + " > " + shellQuote(outPath)
		terminalOut, err := runWithTTY(base, command, input)
		if err != nil {
			t.Fatalf("terminal operation %s failed: %v", args[0], err)
		}
		out := mustReadFile(t, outPath)
		if strings.Contains(out, "Fixture-password-") {
			t.Fatal("command output exposed a password")
		}
		_ = terminalOut // script may echo synthetic input before the child starts.
		return out
	}
	load := func() domain.PlainConfig {
		t.Helper()
		cfg, err := (store.Repository{Path: data}).Load([]byte(master))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	tty("Fixture-password-A\n", "update", "web1", "--password-prompt")
	// Existing username, new-login default, no manually supplied profile alias.
	out := tty("127.0.0.2\n\nubuntu\npassword\nFixture-password-B\n22\n\nsecond host\n", "add", "web2")
	cfg := load()
	firstRef, secondRef := cfg.Hosts["web1"].UserRef, cfg.Hosts["web2"].UserRef
	if firstRef == secondRef || cfg.Users[firstRef].Auth.Password != "Fixture-password-A" || cfg.Users[secondRef].Auth.Password != "Fixture-password-B" {
		t.Fatal("same-name hosts did not retain independent passwords")
	}
	if !strings.Contains(out, "used by this host only") {
		t.Fatal("add did not explain independent login ownership")
	}

	if out, err := run("update", "web2", "--user-ref", firstRef); err != nil || !strings.Contains(out, "shared by web1, web2") {
		t.Fatalf("explicit binding failed: %v", err)
	}
	before := load()
	if _, err := run("update", "web2", "--user", "newlogin"); err == nil {
		t.Fatal("non-interactive shared login update did not require scope")
	}
	if !reflect.DeepEqual(before, load()) {
		t.Fatal("rejected shared update changed configuration")
	}

	// An empty scope answer must cancel before asking for a password or saving.
	command := shellCommand(builtBinaryPath, append(append([]string{}, prefix...), "update", "web2", "--password-prompt")...)
	terminalOut, err := runWithTTY(base, command, "\n")
	if err == nil || strings.Contains(err.Error(), "timed out") || !strings.Contains(terminalOut, "cancelled") || !reflect.DeepEqual(before, load()) {
		t.Fatal("default scope answer did not cancel without saving")
	}

	tty("1\nFixture-password-C\n", "update", "web2", "--password-prompt")
	cfg = load()
	if cfg.Hosts["web2"].UserRef == firstRef || cfg.Users[firstRef].Auth.Password != "Fixture-password-A" || cfg.Users[cfg.Hosts["web2"].UserRef].Auth.Password != "Fixture-password-C" {
		t.Fatal("host-only password prompt modified the shared password")
	}

	if _, err := run("update", "web2", "--user-ref", firstRef); err != nil {
		t.Fatal(err)
	}
	tty("2\nFixture-password-D\n", "update", "web2", "--password-prompt")
	cfg = load()
	if cfg.Hosts["web2"].UserRef != firstRef || cfg.Users[firstRef].Auth.Password != "Fixture-password-D" {
		t.Fatal("explicit all-host edit did not preserve sharing")
	}
	before = load()
	if _, err := run("update", "web2", "--tag", "prod"); err != nil {
		t.Fatal(err)
	}
	before = load()
	tty(strings.Repeat("\n", 7), "update", "web2")
	if !reflect.DeepEqual(before, load()) {
		t.Fatal("full interactive update defaults changed login or binding")
	}
	cancelOutPath := filepath.Join(base, "cancel.out")
	command = shellCommand(builtBinaryPath, append(append([]string{}, prefix...), "update", "web2")...) + " > " + shellQuote(cancelOutPath)
	if terminalOut, err := runWithTTY(base, command, "\n\n\nq\n"); err == nil || strings.Contains(err.Error(), "timed out") || !strings.Contains(terminalOut, "cancelled") || !reflect.DeepEqual(before, load()) {
		t.Fatal("full interactive cancellation changed stored configuration")
	}

	// Explicit menu reuse must neither ask for nor alter the saved password.
	tty("127.0.0.3\n3\n22\n\nshared login fixture\n", "add", "web3")
	cfg = load()
	if cfg.Hosts["web3"].UserRef != firstRef || cfg.Users[firstRef].Auth.Password != "Fixture-password-D" {
		t.Fatal("explicit menu reuse changed authentication")
	}
	// Creating a replacement login while editing must not keep the old password.
	tty("\n\n1\nubuntu\npassword\nFixture-password-E\n22\n\nreplacement\n", "update", "web2")
	cfg = load()
	if cfg.Hosts["web2"].UserRef == firstRef || cfg.Users[cfg.Hosts["web2"].UserRef].Auth.Password != "Fixture-password-E" || cfg.Users[firstRef].Auth.Password != "Fixture-password-D" {
		t.Fatal("new login while editing reused the old password or changed other hosts")
	}

	if out, err := run("show", "web3"); err != nil || !strings.Contains(out, "shared by web1, web3") || strings.Contains(out, "Fixture-password-") {
		t.Fatal("show did not expose sharing safely")
	}
	// Stored configuration remains encrypted; fixture password is never on disk.
	doc, err := os.ReadFile(filepath.Join(data, "users", firstRef+".yaml"))
	if err != nil || strings.Contains(string(doc), "Fixture-password-") {
		t.Fatal("stored password was not encrypted")
	}
}

func TestCLIHiddenPasswordPreservesWhitespace(t *testing.T) {
	if testing.Short() {
		t.Skip("skip e2e in short mode")
	}
	requireScript(t)
	base := shortTempDir(t)
	data, socket := filepath.Join(base, "data"), filepath.Join(base, "agent.sock")
	master, capability := "Fixture-master-spaces", "fixture-spaces"
	bootstrapStoreWithHost(t, data, socket, capability, master)
	defer func() {
		_, _ = runOnessh(base, "--agent-socket", socket, "--agent-capability", capability, "agent", "stop")
	}()
	spaced := " Fixture-password-spaces "
	command := shellCommand(builtBinaryPath, "--data", data, "--agent-socket", socket, "--agent-capability", capability, "update", "web1", "--password-prompt")
	if _, err := runWithTTY(base, command, spaced+"\n"); err != nil {
		t.Fatal("hidden password operation failed")
	}
	cfg, err := (store.Repository{Path: data}).Load([]byte(master))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Users[cfg.Hosts["web1"].UserRef].Auth.Password != spaced {
		t.Fatal("hidden SSH password input removed significant whitespace")
	}
}
