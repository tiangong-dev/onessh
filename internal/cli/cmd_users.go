package cli

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	appusers "onessh/internal/app/users"
	"onessh/internal/domain"
	"onessh/internal/store"

	"github.com/spf13/cobra"
)

func newUserCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user",
		Short: "Manage reusable user profiles",
		Args:  cobra.NoArgs,
	}

	cmd.AddCommand(
		newUserListCmd(opts),
		newUserShowCmd(opts),
		newUserAddCmd(opts),
		newUserUpdateCmd(opts),
		newUserRmCmd(opts),
	)
	return cmd
}

func newUserListCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List user profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cfg, pass, err := loadConfig(opts, repo)
			if err != nil {
				return err
			}
			defer wipe(pass)

			aliases := sortedUserAliases(cfg.Users)

			// Build map: user alias -> list of host aliases that reference it
			hostsByUser := make(map[string][]string)
			for hostAlias, hostCfg := range cfg.Hosts {
				if hostCfg.UserRef != "" {
					hostsByUser[hostCfg.UserRef] = append(hostsByUser[hostCfg.UserRef], hostAlias)
				}
			}
			for _, hosts := range hostsByUser {
				sort.Strings(hosts)
			}

			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ALIAS\tUSER\tAUTH\tUSED_BY")
			for _, alias := range aliases {
				auth := summarizeAuth(cfg.Users[alias].Auth)
				hosts := hostsByUser[alias]
				usedBy := "-"
				if len(hosts) > 0 {
					// Show at most 3 hosts, then "+N more" for the rest.
					usedBy = strings.Join(hosts[:min(3, len(hosts))], ", ")
					if len(hosts) > 3 {
						usedBy += fmt.Sprintf(" (+%d more)", len(hosts)-3)
					}
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", alias, cfg.Users[alias].Name, auth, usedBy)
			}
			_ = w.Flush()

			return nil
		},
	}
	return cmd
}

func newUserShowCmd(opts *rootOptions) *cobra.Command {
	var outputFormat string
	var showSecrets bool

	cmd := &cobra.Command{
		Use:   "show <user-alias>",
		Short: "Show detailed information for a user profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			normalizedFormat, err := validateOutputFormat(outputFormat, "table", "yaml")
			if err != nil {
				return err
			}

			alias := strings.TrimSpace(args[0])
			if alias == "" {
				return errors.New("user alias cannot be empty")
			}

			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cfg, pass, err := loadConfig(opts, repo)
			if err != nil {
				return err
			}
			defer wipe(pass)

			alias = domain.ResolveUserAlias(cfg.Users, alias)
			userCfg, exists := cfg.Users[alias]
			if !exists {
				return fmt.Errorf("user profile %q not found", alias)
			}

			if normalizedFormat == "yaml" {
				outCfg := domain.PlainConfig{
					Hosts: map[string]domain.HostConfig{},
					Users: map[string]domain.UserConfig{alias: userCfg},
				}
				if !showSecrets {
					outCfg = redactConfigForDump(outCfg)
				}
				return renderHostDetailsYAML(cmd.OutOrStdout(), outCfg)
			}

			// Table output
			fmt.Fprintf(cmd.OutOrStdout(), "Alias:     %s\n", alias)
			fmt.Fprintf(cmd.OutOrStdout(), "User:      %s\n", userCfg.Name)
			fmt.Fprintf(cmd.OutOrStdout(), "Auth:      %s\n", summarizeAuth(userCfg.Auth))
			usedBy := hostAliasesUsingUser(cfg, alias)
			if len(usedBy) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Used by:   %s\n", strings.Join(usedBy, ", "))
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Used by:   -\n")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&outputFormat, "output", "o", "table", "Output format (table|yaml)")
	cmd.Flags().BoolVar(&showSecrets, "show-secrets", false, "Include sensitive values (only applies to yaml output)")
	return cmd
}

func newUserAddCmd(opts *rootOptions) *cobra.Command {
	var name string
	var authType string
	var keyPath string
	var password string

	cmd := &cobra.Command{
		Use:   "add <user-alias>",
		Short: "Add a user profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := normalizeUserAlias(args[0])
			if alias == "" {
				return errors.New("user alias cannot be empty")
			}
			if err := validateUserAuthFlagUsage(cmd, authType, keyPath, password); err != nil {
				return err
			}
			warnIfPasswordFlagInsecure(cmd, password)

			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cfg, pass, err := loadConfig(opts, repo)
			if err != nil {
				return err
			}
			defer wipe(pass)

			if _, exists := cfg.Users[alias]; exists {
				return fmt.Errorf("user profile %q already exists", alias)
			}

			userName := strings.TrimSpace(name)
			if userName == "" {
				reader := newPromptReader()
				userName, err = promptNonEmpty(reader, "User", currentUserName())
				if err != nil {
					return err
				}
			}

			var auth domain.AuthConfig
			authType = normalizeAuthType(authType)
			if authType != "" {
				auth, err = authConfigFromFlags(authType, keyPath, password)
				if err != nil {
					return err
				}
			} else {
				reader := newPromptReader()
				auth, err = promptAuthConfig(reader, nil)
				if err != nil {
					return err
				}
			}

			added, err := appusers.Service{}.Add(appusers.AddInput{
				Config: cfg,
				Alias:  alias,
				Name:   userName,
				Auth: appusers.AuthInput{
					Type:     auth.Type,
					KeyPath:  auth.KeyPath,
					Password: auth.Password,
				},
			})
			if err != nil {
				return err
			}
			cfg = added.Config
			alias = added.Alias
			userCfg := added.User
			if err := repo.Save(cfg, pass); err != nil {
				return err
			}

			opts.logEvent("add_user", alias, "", userCfg.Name, "ok", nil)
			fmt.Fprintf(cmd.OutOrStdout(), "✔ user profile %s added (%s)\n", alias, userCfg.Name)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Username value for this profile")
	cmd.Flags().StringVar(&authType, "auth-type", "", "Auth type (key|password)")
	cmd.Flags().StringVar(&keyPath, "key-path", "", "SSH private key path when auth-type=key")
	cmd.Flags().StringVar(&password, "password", "", passwordFlagHelp)
	return cmd
}

func newUserUpdateCmd(opts *rootOptions) *cobra.Command {
	var name string
	var authType string
	var keyPath string
	var password string

	cmd := &cobra.Command{
		Use:   "update <user-alias>",
		Short: "Update a user profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := strings.TrimSpace(args[0])
			if alias == "" {
				return errors.New("user alias cannot be empty")
			}
			if err := validateUserAuthFlagUsage(cmd, authType, keyPath, password); err != nil {
				return err
			}
			warnIfPasswordFlagInsecure(cmd, password)

			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cfg, pass, err := loadConfig(opts, repo)
			if err != nil {
				return err
			}
			defer wipe(pass)

			alias = domain.ResolveUserAlias(cfg.Users, alias)
			userCfg, exists := cfg.Users[alias]
			if !exists {
				return fmt.Errorf("user profile %q does not exist", alias)
			}
			usedBy := hostAliasesUsingUser(cfg, alias)
			if len(usedBy) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "Updating saved login %s for host(s): %s. Remote accounts are not changed.\n", alias, strings.Join(usedBy, ", "))
			}

			nameChanged := false
			authChanged := false
			if strings.TrimSpace(name) != "" {
				userCfg.Name = strings.TrimSpace(name)
				nameChanged = true
			}

			authType = normalizeAuthType(authType)
			if authType != "" {
				userCfg.Auth, err = authConfigFromFlags(authType, keyPath, password)
				if err != nil {
					return err
				}
				authChanged = true
			} else if strings.TrimSpace(name) == "" {
				reader := newPromptReader()
				userCfg.Name, err = promptNonEmpty(reader, "User", userCfg.Name)
				if err != nil {
					return err
				}
				nameChanged = true
				userCfg.Auth, err = promptAuthConfig(reader, &userCfg.Auth)
				if err != nil {
					return err
				}
				authChanged = true
			}

			updateInput := appusers.UpdateInput{
				Config: cfg,
				Alias:  alias,
			}
			if nameChanged {
				updateInput.Name = userCfg.Name
				updateInput.NameChanged = true
			}
			if authChanged {
				updateInput.Auth = authUpdateFromConfig(userCfg.Auth)
			}
			updated, err := appusers.Service{}.Update(updateInput)
			if err != nil {
				return err
			}
			cfg = updated.Config
			userCfg = updated.User
			if err := repo.Save(cfg, pass); err != nil {
				return err
			}

			opts.logEvent("update_user", alias, "", userCfg.Name, "ok", nil)
			fmt.Fprintf(cmd.OutOrStdout(), "✔ user profile %s updated\n", alias)
			if len(usedBy) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Saved login updated for: %s\n", strings.Join(usedBy, ", "))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Username value for this profile")
	cmd.Flags().StringVar(&authType, "auth-type", "", "Auth type (key|password)")
	cmd.Flags().StringVar(&keyPath, "key-path", "", "SSH private key path when auth-type=key")
	cmd.Flags().StringVar(&password, "password", "", passwordFlagHelp)
	return cmd
}

func newUserRmCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rm <user-alias>",
		Short: "Remove a user profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := strings.TrimSpace(args[0])
			if alias == "" {
				return errors.New("user alias cannot be empty")
			}

			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cfg, pass, err := loadConfig(opts, repo)
			if err != nil {
				return err
			}
			defer wipe(pass)

			alias = domain.ResolveUserAlias(cfg.Users, alias)
			removed, err := appusers.Service{}.Remove(appusers.RemoveInput{
				Config: cfg,
				Alias:  alias,
			})
			if err != nil {
				if errors.Is(err, appusers.ErrUserInUse) {
					return fmt.Errorf("%w. Please remove these hosts first", err)
				}
				return err
			}
			cfg = removed.Config
			if err := repo.Save(cfg, pass); err != nil {
				return err
			}

			opts.logEvent("rm_user", alias, "", "", "ok", nil)
			fmt.Fprintf(cmd.OutOrStdout(), "✔ user profile %s removed\n", alias)
			return nil
		},
	}
	return cmd
}

func newPasswdCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "passwd",
		Short: "Change master password",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repo, err := opts.repository()
			if err != nil {
				return err
			}

			currentPassphrase, err := promptRequiredPassword("Enter current master password: ")
			if err != nil {
				return err
			}
			defer wipe(currentPassphrase)

			newPassphrase, err := promptRequiredPassword("Enter new master password: ")
			if err != nil {
				return err
			}
			defer wipe(newPassphrase)

			confirmPassphrase, err := promptRequiredPassword("Confirm new master password: ")
			if err != nil {
				return err
			}
			defer wipe(confirmPassphrase)

			if !bytes.Equal(newPassphrase, confirmPassphrase) {
				return errors.New("new passwords do not match")
			}

			cache, err := opts.passphraseStore(repo.Path)
			if err != nil {
				return err
			}
			if err := changeMasterPassword(repo, cache, currentPassphrase, newPassphrase); err != nil {
				if errors.Is(err, store.ErrConfigNotFound) {
					return fmt.Errorf("%w (run `onessh init` first)", err)
				}
				return err
			}

			opts.logEvent("passwd", "", "", "", "ok", nil)
			fmt.Fprintln(cmd.OutOrStdout(), "✔ master password updated")
			return nil
		},
	}
	return cmd
}

func newLogoutCmd(opts *rootOptions) *cobra.Command {
	var clearAllConfigs bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Clear cached master password for current config",
		Long: "Clear the cached master password for the current data directory.\n\n" +
			"Use --all to clear cached master passwords for every data directory in this agent (other agent keys are left intact).\n\n" +
			"To clear all cached passwords and tokens in the agent, use 'onessh agent clear-all'.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if clearAllConfigs {
				socketPath, err := resolveAgentSocketPath(opts.agentSocket)
				if err != nil {
					return err
				}
				if err := clearPassphraseCacheByPrefix(
					socketPath,
					cacheKeyNamespaceV1,
					resolveAgentCapability(opts.agentCapability),
				); err != nil {
					return fmt.Errorf("clear cached passphrases: %w", err)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "✔ all cached master passwords cleared")
				return nil
			}

			repo, err := opts.repository()
			if err != nil {
				return err
			}

			cache, err := opts.passphraseStore(repo.Path)
			if err != nil {
				return err
			}
			if !cache.IsEnabled() {
				fmt.Fprintln(cmd.OutOrStdout(), "Master password cache is disabled.")
				return nil
			}
			if err := cache.Clear(); err != nil {
				return fmt.Errorf("clear cache: %w", err)
			}

			fmt.Fprintln(cmd.OutOrStdout(), "✔ master password cache cleared")
			return nil
		},
	}
	cmd.Flags().BoolVar(&clearAllConfigs, "all", false, "Clear cached master passwords for all data directories in this agent")
	return cmd
}

type masterPasswordRepository interface {
	Load([]byte) (domain.PlainConfig, error)
	SaveWithReset(domain.PlainConfig, []byte) error
}

func changeMasterPassword(
	repo masterPasswordRepository,
	cache passphraseStore,
	currentPassphrase, newPassphrase []byte,
) error {
	if len(bytes.TrimSpace(currentPassphrase)) == 0 {
		return errors.New("current password cannot be empty")
	}
	if len(bytes.TrimSpace(newPassphrase)) == 0 {
		return errors.New("new password cannot be empty")
	}
	if bytes.Equal(currentPassphrase, newPassphrase) {
		return errors.New("new password must be different from current password")
	}

	cfg, err := repo.Load(currentPassphrase)
	if err != nil {
		return err
	}
	if err := repo.SaveWithReset(cfg, newPassphrase); err != nil {
		return err
	}
	if cache != nil && cache.IsEnabled() {
		_ = cache.Set(newPassphrase)
	}
	return nil
}
