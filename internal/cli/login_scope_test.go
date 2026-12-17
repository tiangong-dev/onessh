package cli

import (
	"bufio"
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"

	"onessh/internal/domain"
)

func TestExistingLoginAliasCannotRedirectCredentialUpdate(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Users["ops.prod"] = domain.UserConfig{Name: "first", Auth: domain.AuthConfig{Type: "password", Password: "first-fixture"}}
	cfg.Users["opsprod"] = domain.UserConfig{Name: "second", Auth: domain.AuthConfig{Type: "password", Password: "second-fixture"}}
	cfg.Hosts["mac"] = domain.HostConfig{Host: "mac.example", UserRef: "ops.prod", Port: 22}
	cfg.Hosts["build"] = domain.HostConfig{Host: "build.example", UserRef: "opsprod", Port: 22}
	cmd := newUpdateCmd(&rootOptions{})
	if err := cmd.ParseFlags([]string{"--password", "replacement-fixture"}); err != nil {
		t.Fatal(err)
	}
	got, _, host, err := applyHostUpdateFlagsWithServices(cmd, cfg, "mac", cfg.Hosts["mac"], hostUpdateFlagValues{passwordFlag: "replacement-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if host.UserRef != "ops.prod" || got.Users["ops.prod"].Auth.Password != "replacement-fixture" || got.Users["opsprod"] != cfg.Users["opsprod"] {
		t.Fatal("alias normalization redirected a credential update to another login")
	}
}

func TestExplicitUserCommandsPreserveExactStoredAlias(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Users["ops.prod"] = domain.UserConfig{Name: "first", Auth: domain.AuthConfig{Type: "key", KeyPath: "/tmp/first"}}
	cfg.Users["opsprod"] = domain.UserConfig{Name: "second", Auth: domain.AuthConfig{Type: "key", KeyPath: "/tmp/second"}}
	pass := []byte("fixture-master")
	opts, repo := prepareNonInteractiveCLITest(t, cfg, pass)
	var out bytes.Buffer
	show := newUserShowCmd(opts)
	show.SetOut(&out)
	show.SetArgs([]string{"ops.prod"})
	if err := show.Execute(); err != nil || !strings.Contains(out.String(), "first") || strings.Contains(out.String(), "second") {
		t.Fatal("user show selected a different normalized alias")
	}
	update := newUserUpdateCmd(opts)
	update.SetOut(&out)
	update.SetArgs([]string{"ops.prod", "--name", "renamed"})
	if err := update.Execute(); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Load(pass)
	if err != nil || got.Users["ops.prod"].Name != "renamed" || got.Users["opsprod"] != cfg.Users["opsprod"] {
		t.Fatal("user update selected a different normalized alias")
	}
	remove := newUserRmCmd(opts)
	remove.SetOut(&out)
	remove.SetArgs([]string{"ops.prod"})
	if err := remove.Execute(); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Load(pass)
	if err != nil || len(got.Users) != 1 || got.Users["opsprod"] != cfg.Users["opsprod"] {
		t.Fatal("user remove selected a different normalized alias")
	}
}

func TestNonTerminalCannotAuthorizeInteractiveSharedEdit(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Users["office"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "key", KeyPath: "/tmp/original"}}
	cfg.Hosts["mac"] = domain.HostConfig{UserRef: "office"}
	cfg.Hosts["build"] = domain.HostConfig{UserRef: "office"}
	before := cloneLoginMaps(cfg)
	_, err := maybeEditSelectedUserProfile(bufio.NewReader(strings.NewReader("2\nnewlogin\nkey\n/tmp/new\n")), &cfg, "office", "mac")
	if err == nil || !reflect.DeepEqual(cfg, before) {
		t.Fatal("piped input authorized a shared credential edit without explicit flags")
	}
}

func TestPromptOptionalAcceptsFinalLineButNotEmptyEOF(t *testing.T) {
	got, err := promptOptional(bufio.NewReader(strings.NewReader("alice")), "User", "")
	if err != nil || got != "alice" {
		t.Fatalf("final unterminated field = %q, %v", got, err)
	}
	_, err = promptOptional(bufio.NewReader(strings.NewReader("")), "User", "default")
	if err != io.EOF {
		t.Fatalf("empty EOF must cancel rather than accept defaults: %v", err)
	}
}

func TestCreateLoginNeverReusesSameUsername(t *testing.T) {
	cfg := domain.NewPlainConfig()
	original := domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "old-fixture"}}
	cfg.Users["lbb"] = original
	cfg.Users["lbb-2"] = original
	reader := bufio.NewReader(strings.NewReader("lbb\nkey\n/tmp/new-key\n"))
	ref, err := createUserProfile(reader, &cfg, "lbb", nil)
	if err != nil {
		t.Fatal(err)
	}
	if ref == "lbb" || ref == "lbb-2" {
		t.Fatalf("new login reused an existing profile: %s", ref)
	}
	if got := cfg.Users[ref]; got.Name != "lbb" || got.Auth.Type != "key" || got.Auth.KeyPath != "/tmp/new-key" || got.Auth.Password != "" {
		t.Fatalf("new login did not collect independent authentication")
	}
	if !reflect.DeepEqual(cfg.Users["lbb"], original) || !reflect.DeepEqual(cfg.Users["lbb-2"], original) {
		t.Fatal("creation changed existing login")
	}
}

func TestLoginScopePromptDefaultsAndCancellation(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Hosts["build"] = domain.HostConfig{UserRef: "office"}
	for _, tc := range []struct {
		input, want string
		keep, fail  bool
	}{
		{input: "\n", keep: true},
		{input: "\n", fail: true},
		{input: "q\n", keep: true, fail: true},
		{input: "", keep: true, fail: true},
		{input: "bad\n1\n", want: "host"},
		{input: "2\n", want: "shared"},
	} {
		var out bytes.Buffer
		got, err := promptLoginScope(bufio.NewReader(strings.NewReader(tc.input)), &out, cfg, "mac", "office", tc.keep)
		if (err != nil) != tc.fail || got != tc.want {
			t.Fatalf("input %q keep=%v: got %q, %v", tc.input, tc.keep, got, err)
		}
		if !strings.Contains(out.String(), "build, mac") {
			t.Fatal("scope prompt did not include the host being rebound")
		}
	}
}

func TestCreateLoginCancellationPreservesExisting(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Users["lbb"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "fixture"}}
	before := cloneLoginMaps(cfg)
	defaultAuth := cfg.Users["lbb"].Auth
	_, err := createUserProfile(bufio.NewReader(strings.NewReader("lbb\nkey\n")), &cfg, "lbb", &defaultAuth)
	if err == nil || !reflect.DeepEqual(cfg, before) {
		t.Fatal("cancelled login creation must not reuse or change existing credentials")
	}
}

func TestHostUpdateScopeRoutingAndFailureIsolation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		fail bool
	}{
		{"bind only", []string{"--user-ref", "other"}, false},
		{"host fields only", []string{"--port", "2200"}, false},
		{"detach without changing credentials", []string{"--scope", "host"}, false},
		{"isolated rename", []string{"--scope", "host", "--user", "newlogin"}, false},
		{"explicit shared rename", []string{"--scope", "shared", "--user", "newlogin"}, false},
		{"rename without scope", []string{"--user", "newlogin"}, true},
		{"key without scope", []string{"--key-path", "/tmp/key"}, true},
		{"auth without scope", []string{"--auth-type", "password"}, true},
		{"invalid host after detach", []string{"--scope", "host", "--host", " "}, true},
		{"alias collision after detach", []string{"--scope", "host", "--alias", "build"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := domain.NewPlainConfig()
			cfg.Users["office"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "fixture"}}
			cfg.Users["other"] = cfg.Users["office"]
			cfg.Hosts["mac"] = domain.HostConfig{Host: "mac.example", UserRef: "office", Port: 22}
			cfg.Hosts["build"] = domain.HostConfig{Host: "build.example", UserRef: "office", Port: 22}
			before := cloneLoginMaps(cfg)
			cmd := newUpdateCmd(&rootOptions{})
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			get := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
			port, _ := cmd.Flags().GetInt("port")
			got, _, host, err := applyHostUpdateFlagsWithServices(cmd, cfg, "mac", cfg.Hosts["mac"], hostUpdateFlagValues{
				userRefFlag: get("user-ref"), userFlag: get("user"), keyPathFlag: get("key-path"),
				authTypeFlag: get("auth-type"), hostFlag: get("host"), aliasFlag: get("alias"), portFlag: port,
			})
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(cfg, before) {
				t.Fatal("service bridge mutated input configuration")
			}
			if tc.fail {
				return
			}
			if get("scope") == "host" {
				if host.UserRef == "office" || got.Users["office"] != before.Users["office"] {
					t.Fatal("host-only edit changed shared login")
				}
				if got.Users[host.UserRef].Auth != before.Users["office"].Auth {
					t.Fatal("detachment/username edit unexpectedly changed authentication")
				}
			}
			if get("scope") == "shared" && got.Users["office"].Name != "newlogin" {
				t.Fatal("shared rename was not applied")
			}
		})
	}
}

func TestSharedLoginCLIUpdateScope(t *testing.T) {
	for _, tc := range []struct {
		name, scope, bind string
		wantError         bool
	}{
		{name: "missing scope", wantError: true},
		{name: "host only", scope: "host"},
		{name: "shared", scope: "shared"},
		{name: "invalid", scope: "all", wantError: true},
		{name: "rebind to another hosts login", bind: "other", wantError: true},
		{name: "rebind independently", bind: "other", scope: "host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := domain.NewPlainConfig()
			cfg.Users["office"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "old-fixture"}}
			cfg.Users["other"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "other-fixture"}}
			cfg.Hosts["mac"] = domain.HostConfig{Host: "mac.example", UserRef: "office", Port: 22}
			cfg.Hosts["build"] = domain.HostConfig{Host: "build.example", UserRef: "office", Port: 22}
			cfg.Hosts["dev"] = domain.HostConfig{Host: "dev.example", UserRef: "other", Port: 22}
			pass := []byte("fixture-master")
			opts, repo := prepareNonInteractiveCLITest(t, cfg, pass)
			cmd := newUpdateCmd(opts)
			var output bytes.Buffer
			cmd.SetOut(&output)
			cmd.SetErr(&output)
			args := []string{"mac", "--password", "new-fixture"}
			if tc.scope != "" {
				args = append(args, "--scope", tc.scope)
			}
			if tc.bind != "" {
				args = append(args, "--user-ref", tc.bind)
			}
			cmd.SetArgs(args)
			err := cmd.Execute()
			got, loadErr := repo.Load(pass)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if tc.wantError {
				if err == nil {
					t.Fatal("ambiguous/invalid shared update succeeded")
				}
				if !reflect.DeepEqual(got, cfg) {
					t.Fatal("rejected update changed stored configuration")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ref := got.Hosts["mac"].UserRef
			if got.Users[ref].Auth.Password != "new-fixture" {
				t.Fatal("selected host did not receive updated password")
			}
			if tc.scope == "host" {
				if ref == "office" || ref == "other" {
					t.Fatal("host-only update did not detach")
				}
				if got.Users["office"] != cfg.Users["office"] || got.Users["other"] != cfg.Users["other"] {
					t.Fatal("host-only update changed another hosts credentials")
				}
			} else if got.Users["office"].Auth.Password != "new-fixture" || ref != "office" {
				t.Fatal("explicit shared update did not preserve sharing")
			}
		})
	}
}

func TestHostPasswordPromptValidation(t *testing.T) {
	for _, args := range [][]string{
		{"mac", "--password-prompt", "--password", "fixture"},
		{"mac", "--password-prompt"},
	} {
		cmd := newUpdateCmd(&rootOptions{})
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--password-prompt") || strings.Contains(err.Error(), "unknown flag") {
			t.Fatalf("expected password prompt validation before config load, got %v", err)
		}
	}
}

func TestHostDetailsExposeSharingWithoutPassword(t *testing.T) {
	cfg := domain.NewPlainConfig()
	cfg.Users["office"] = domain.UserConfig{Name: "lbb", Auth: domain.AuthConfig{Type: "password", Password: "hidden-fixture"}}
	cfg.Hosts["mac"] = domain.HostConfig{Host: "mac.example", UserRef: "office"}
	cfg.Hosts["build"] = domain.HostConfig{Host: "build.example", UserRef: "office"}
	var out bytes.Buffer
	renderHostDetailsTable(&out, "mac", cfg.Hosts["mac"], cfg)
	if !strings.Contains(out.String(), "build, mac") || strings.Contains(out.String(), "hidden-fixture") {
		t.Fatalf("missing sharing information or exposed password: %s", out.String())
	}
}
