package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstConnectPasswordAuthWithoutPrestartedAgent(t *testing.T) {
	requireScript(t)

	baseDir := shortTempDir(t)
	dataDir := filepath.Join(baseDir, "data")
	bootstrapSock := filepath.Join(baseDir, "bootstrap.sock")
	bootstrapCap := "bootstrap-cap"
	masterPass := "master-pass-123"
	sshPass := "ssh-pass-456"

	bootstrapStoreWithHost(t, dataDir, bootstrapSock, bootstrapCap, masterPass)

	// Switch web1 to password auth using the already-running bootstrap agent, then stop it so no agent is running.
	if out, err := runOnessh(
		baseDir,
		"--data", dataDir,
		"--agent-socket", bootstrapSock,
		"--agent-capability", bootstrapCap,
		"update", "web1",
		"--auth-type", "password",
		"--password", sshPass,
	); err != nil {
		t.Fatalf("bootstrap update web1: %v\n%s", err, out)
	}
	_, _ = runOnessh(baseDir, "--agent-socket", bootstrapSock, "--agent-capability", bootstrapCap, "agent", "stop")

	fakeBin := filepath.Join(baseDir, "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatalf("mkdir fakeBin: %v", err)
	}
	capturedPath := filepath.Join(baseDir, "captured-ssh-pass.txt")
	fakeSSH := filepath.Join(fakeBin, "ssh")
	fakeSSHScript := fmt.Sprintf(`#!/bin/sh
set -eu
pw="$("$SSH_ASKPASS" "ubuntu@127.0.0.1's password: ")"
printf '%%s\n' "$pw" >> %s
`, shellQuote(capturedPath))
	if err := os.WriteFile(fakeSSH, []byte(fakeSSHScript), 0o755); err != nil {
		t.Fatalf("write fake ssh: %v", err)
	}

	fakeHome := filepath.Join(baseDir, "home")
	if err := os.MkdirAll(fakeHome, 0o755); err != nil {
		t.Fatalf("mkdir fakeHome: %v", err)
	}
	t.Cleanup(func() {
		socks, _ := filepath.Glob(filepath.Join(fakeHome, ".config", "onessh", "agents", "*.sock"))
		for _, s := range socks {
			_ = os.Remove(s)
		}
	})

	// Restrict PATH to fakeBin so pre-installed sshpass (e.g. /usr/bin/sshpass on
	// Ubuntu CI runners) cannot bypass the SSH_ASKPASS fallback path under test.
	runEnv := fmt.Sprintf(
		"env -u XDG_RUNTIME_DIR -u ONESSH_AGENT_SOCKET -u ONESSH_AGENT_CAPABILITY -u SHUSH_CAPABILITY HOME=%s PATH=%s",
		shellQuote(fakeHome),
		shellQuote(fakeBin),
	)
	onesshBin := shellQuote(builtBinaryPath)
	quotedData := shellQuote(dataDir)

	// 1) First connect with no pre-started agent, no explicit agent flags, and no sshpass.
	// 2) Second connect in the same shell reuses the cached master password without re-prompting.
	// 3) Third connect with --no-cache after stopping the agent exercises RegisterAskPassToken's own startup path.
	// Note: do not end command with `exit $rc` because runWithTTY appends its exit-marker suffix.
	cmd := fmt.Sprintf(
		"%s %s --data %s web1 && %s %s --data %s web1 && %s %s --data %s agent stop && %s %s --no-cache --data %s web1; rc=$?; %s %s --data %s agent stop >/dev/null 2>&1 || true; test \"$rc\" -eq 0",
		runEnv, onesshBin, quotedData,
		runEnv, onesshBin, quotedData,
		runEnv, onesshBin, quotedData,
		runEnv, onesshBin, quotedData,
		runEnv, onesshBin, quotedData,
	)

	out, err := runWithTTY(baseDir, cmd, masterPass+"\n"+masterPass+"\n")
	if err != nil {
		t.Fatalf("first/second/no-cache connect failed: %v\noutput:\n%s", err, out)
	}

	gotLines := strings.Split(strings.TrimSpace(mustReadFile(t, capturedPath)), "\n")
	if len(gotLines) != 3 {
		t.Fatalf("expected 3 askpass captures, got %d: %#v\noutput:\n%s", len(gotLines), gotLines, out)
	}
	for i, line := range gotLines {
		if line != sshPass {
			t.Fatalf("capture[%d]: want=%q got=%q", i, sshPass, line)
		}
	}
	if count := strings.Count(out, "Enter master password:"); count != 2 {
		t.Fatalf("expected 2 master password prompts (1st connect + --no-cache), got %d\noutput:\n%s", count, out)
	}
}
