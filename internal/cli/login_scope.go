package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"onessh/internal/domain"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func promptLoginSelection(reader *bufio.Reader, items []string, defaultIndex int) (int, error) {
	out := promptWriter()
	fmt.Fprintln(out, "SSH login:")
	for i, item := range items {
		fmt.Fprintf(out, "  %d) %s\n", i+1, item)
	}
	for {
		value, err := promptOptional(reader, "Choose login (q to cancel)", strconv.Itoa(defaultIndex+1))
		if err != nil {
			return 0, err
		}
		if strings.EqualFold(value, "q") {
			return 0, errors.New("login selection cancelled; nothing saved")
		}
		index, err := strconv.Atoi(value)
		if err == nil && index >= 1 && index <= len(items) {
			return index - 1, nil
		}
		fmt.Fprintf(out, "Choose a number from 1 to %d.\n", len(items))
	}
}

// Include the host being bound, even if it does not yet reference this login.
func loginAffectedHosts(cfg domain.PlainConfig, hostAlias, userRef string) []string {
	hosts := hostAliasesUsingUser(cfg, userRef)
	for _, alias := range hosts {
		if alias == hostAlias {
			return hosts
		}
	}
	hosts = append(hosts, hostAlias)
	sort.Strings(hosts)
	return hosts
}

func cloneLoginMaps(cfg domain.PlainConfig) domain.PlainConfig {
	users := make(map[string]domain.UserConfig, len(cfg.Users))
	for alias, user := range cfg.Users {
		users[alias] = user
	}
	hosts := make(map[string]domain.HostConfig, len(cfg.Hosts))
	for alias, host := range cfg.Hosts {
		hosts[alias] = host
	}
	cfg.Users, cfg.Hosts = users, hosts
	return cfg
}

func promptLoginScope(reader *bufio.Reader, out io.Writer, cfg domain.PlainConfig, hostAlias, userRef string, allowKeep bool) (string, error) {
	hosts := loginAffectedHosts(cfg, hostAlias, userRef)
	fmt.Fprintf(out, "Saved login %s is shared by: %s.\n", userRef, strings.Join(hosts, ", "))
	fmt.Fprintln(out, "1) Edit for this host only (save separately; stop following shared updates)")
	fmt.Fprintf(out, "2) Edit for all %d hosts (keep sharing %s)\n", len(hosts), userRef)
	if allowKeep {
		fmt.Fprintln(out, "Enter) Keep login unchanged")
	} else {
		fmt.Fprintln(out, "Enter) Cancel without saving")
	}
	fmt.Fprintln(out, "This changes saved login information, not the remote account.")
	for {
		fmt.Fprint(out, "Choose 1/2 (q to cancel): ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf("login update cancelled: %w", err)
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "1":
			return "host", nil
		case "2":
			return "shared", nil
		case "":
			if allowKeep {
				return "", nil
			}
			return "", errors.New("login update cancelled; nothing saved")
		case "q", "cancel":
			return "", errors.New("login update cancelled; nothing saved")
		default:
			fmt.Fprintln(out, "Choose 1 or 2, or q to cancel.")
		}
	}
}

func validateHostLoginFlags(cmd *cobra.Command) error {
	scope, _ := cmd.Flags().GetString("scope")
	if cmd.Flags().Changed("scope") && scope != "host" && scope != "shared" {
		return errors.New("--scope must be host or shared")
	}
	prompt, _ := cmd.Flags().GetBool("password-prompt")
	if !prompt {
		return nil
	}
	if cmd.Flags().Changed("password") || cmd.Flags().Changed("key-path") {
		return errors.New("--password-prompt cannot be combined with --password or --key-path")
	}
	if cmd.Flags().Changed("auth-type") {
		auth, _ := cmd.Flags().GetString("auth-type")
		if normalizeAuthType(auth) != "password" {
			return errors.New("--password-prompt requires password authentication")
		}
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("--password-prompt requires an interactive terminal")
	}
	return nil
}

func loginFieldsChanged(cmd *cobra.Command) bool {
	for _, name := range []string{"user", "auth-type", "key-path", "password", "password-prompt"} {
		if cmd.Flags().Changed(name) {
			if name == "password-prompt" {
				enabled, _ := cmd.Flags().GetBool(name)
				if !enabled {
					continue
				}
			}
			return true
		}
	}
	return false
}

func renderLoginUsage(out io.Writer, cfg domain.PlainConfig, hostAlias string) {
	host, ok := cfg.Hosts[hostAlias]
	if !ok {
		return
	}
	user, ok := cfg.Users[host.UserRef]
	if !ok {
		return
	}
	hosts := hostAliasesUsingUser(cfg, host.UserRef)
	fmt.Fprintf(out, "SSH login: %s; saved configuration: %s\n", user.Name, host.UserRef)
	if len(hosts) > 1 {
		fmt.Fprintf(out, "Login usage: shared by %s\n", strings.Join(hosts, ", "))
	} else {
		fmt.Fprintln(out, "Login usage: used by this host only")
	}
}
