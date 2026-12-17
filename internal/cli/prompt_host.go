package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"onessh/internal/domain"

	"github.com/manifoldco/promptui"
	"golang.org/x/term"
)

func promptHostConfig(cfg *domain.PlainConfig, existing *domain.HostConfig, hostAlias string) (domain.HostConfig, error) {
	if cfg == nil {
		return domain.HostConfig{}, errors.New("config is required")
	}
	if cfg.Users == nil {
		cfg.Users = map[string]domain.UserConfig{}
	}

	inputReader := newPromptReader()
	defaultUserName := currentUserName()
	defaultUserRef := ""
	defaultUserAuth := domain.AuthConfig{
		Type:    "key",
		KeyPath: "~/.ssh/id_ed25519",
	}

	defaultHost := ""
	defaultPort := 22
	defaultProxyJump := ""
	defaultDescription := ""
	defaultEnv := map[string]string{}
	defaultPreConnect := []string{}
	defaultPostConnect := []string{}
	defaultTags := []string{}

	if existing != nil {
		defaultHost = existing.Host
		if existing.UserRef != "" {
			if userCfg, ok := cfg.Users[existing.UserRef]; ok && strings.TrimSpace(userCfg.Name) != "" {
				defaultUserRef = existing.UserRef
				defaultUserName = strings.TrimSpace(userCfg.Name)
				if normalizeAuthType(userCfg.Auth.Type) != "" {
					defaultUserAuth = userCfg.Auth
				}
			}
		}
		if existing.Port > 0 {
			defaultPort = existing.Port
		}
		defaultProxyJump = existing.ProxyJump
		defaultEnv = existing.Env
		defaultPreConnect = cloneStringSlice(existing.PreConnect)
		defaultPostConnect = cloneStringSlice(existing.PostConnect)
		defaultDescription = existing.Description
		defaultTags = cloneStringSlice(existing.Tags)
	}

	host, err := promptNonEmpty(inputReader, "Host IP/Domain", defaultHost)
	if err != nil {
		return domain.HostConfig{}, err
	}

	existingUserAliases := map[string]struct{}{}
	for alias := range cfg.Users {
		existingUserAliases[alias] = struct{}{}
	}

	userRef, err := promptUserRefForHost(inputReader, cfg, defaultUserRef, defaultUserName, &defaultUserAuth)
	if err != nil {
		return domain.HostConfig{}, err
	}
	if existing != nil {
		if _, existedBefore := existingUserAliases[userRef]; existedBefore {
			userRef, err = maybeEditSelectedUserProfile(inputReader, cfg, userRef, hostAlias)
			if err != nil {
				return domain.HostConfig{}, err
			}
		}
	}

	port, err := promptPort(inputReader, defaultPort)
	if err != nil {
		return domain.HostConfig{}, err
	}

	proxyJump, err := promptOptional(inputReader, "Proxy jump (alias or user@host:port, leave empty to skip)", defaultProxyJump)
	if err != nil {
		return domain.HostConfig{}, err
	}

	description, err := promptOptional(inputReader, "Description", defaultDescription)
	if err != nil {
		return domain.HostConfig{}, err
	}

	return domain.HostConfig{
		Host:        host,
		Description: strings.TrimSpace(description),
		UserRef:     userRef,
		Port:        port,
		ProxyJump:   proxyJump,
		Env:         defaultEnv,
		PreConnect:  defaultPreConnect,
		PostConnect: defaultPostConnect,
		Tags:        defaultTags,
	}, nil
}

func promptUserRefForHost(
	reader *bufio.Reader,
	cfg *domain.PlainConfig,
	defaultUserRef, defaultUserName string,
	defaultUserAuth *domain.AuthConfig,
) (string, error) {
	if cfg.Users == nil {
		cfg.Users = map[string]domain.UserConfig{}
	}

	if len(cfg.Users) == 0 {
		return createUserProfile(reader, cfg, defaultUserName, defaultUserAuth)
	}
	return promptUserRefSelect(reader, cfg, defaultUserRef, defaultUserName, defaultUserAuth)
}

const selectPageSize = 10

func promptUserRefSelect(
	reader *bufio.Reader,
	cfg *domain.PlainConfig,
	defaultUserRef, defaultUserName string,
	defaultUserAuth *domain.AuthConfig,
) (string, error) {
	aliases := sortedUserAliases(cfg.Users)
	items := make([]string, 0, len(aliases)+2)
	items = append(items, "Create login for this host (do not reuse saved credentials)")
	items = append(items, "Use existing login by configuration name")
	for _, alias := range aliases {
		user := cfg.Users[alias]
		usedBy := strings.Join(hostAliasesUsingUser(*cfg, alias), ", ")
		if usedBy == "" {
			usedBy = "no hosts"
		}
		items = append(items, fmt.Sprintf("Use %s — SSH user %s, %s; used by %s", alias, user.Name, user.Auth.Type, usedBy))
	}

	cursorPos := 0
	if defaultUserRef != "" {
		for i, alias := range aliases {
			if alias == defaultUserRef {
				cursorPos = i + 2 // +2 for "new" and "input alias"
				break
			}
		}
	}

	pageSize := selectPageSize
	if len(items) < pageSize {
		pageSize = len(items)
	}
	prompt := promptui.Select{
		Label:             "SSH login (new for this host, or explicitly reuse a saved login)",
		Items:             items,
		CursorPos:         cursorPos,
		Size:              pageSize,
		HideHelp:          true,
		StartInSearchMode: false,
	}

	var index int
	var err error
	if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		index, _, err = prompt.Run()
	} else {
		index, err = promptLoginSelection(reader, items, cursorPos)
	}
	if err != nil {
		return "", err
	}
	switch index {
	case 0:
		return createUserProfile(reader, cfg, defaultUserName, defaultUserAuth)
	case 1:
		return promptUserRefByAlias(reader, cfg)
	default:
		return aliases[index-2], nil
	}
}

func promptUserRefByAlias(reader *bufio.Reader, cfg *domain.PlainConfig) (string, error) {
	out := promptWriter()
	for {
		alias, err := promptNonEmpty(reader, "Saved login configuration name (not SSH username)", "")
		if err != nil {
			return "", err
		}
		alias = domain.ResolveUserAlias(cfg.Users, alias)
		if alias == "" {
			fmt.Fprintln(out, "User profile alias cannot be empty.")
			continue
		}
		if _, ok := cfg.Users[alias]; ok {
			return alias, nil
		}
		fmt.Fprintf(out, "User profile %q not found. Please try again.\n", alias)
	}
}

func createUserProfile(
	reader *bufio.Reader,
	cfg *domain.PlainConfig,
	defaultUserName string,
	defaultUserAuth *domain.AuthConfig,
) (string, error) {
	out := promptWriter()
	userName, err := promptNonEmpty(reader, "SSH login username (saved separately for this host)", defaultUserName)
	if err != nil {
		return "", err
	}
	userName = strings.TrimSpace(userName)

	// New means new credentials, including when editing a password-based host.
	// An existing key path may still be used without copying the private key.
	defaultAuth := domain.AuthConfig{Type: "key", KeyPath: "~/.ssh/id_ed25519"}
	if defaultUserAuth != nil {
		defaultAuth = *defaultUserAuth
		defaultAuth.Password = ""
	}
	auth, err := promptAuthConfig(reader, &defaultAuth)
	if err != nil {
		return "", err
	}
	alias := uniqueUserAlias(cfg.Users, userName)
	cfg.Users[alias] = domain.UserConfig{Name: userName, Auth: auth}
	fmt.Fprintf(out, "New login %s prepared; no existing login was reused.\n", alias)
	return alias, nil
}

func maybeEditSelectedUserProfile(reader *bufio.Reader, cfg *domain.PlainConfig, userRef, hostAlias string) (string, error) {
	userCfg, exists := cfg.Users[userRef]
	if !exists {
		return "", fmt.Errorf("saved login %q not found", userRef)
	}

	scope := "shared"
	if len(loginAffectedHosts(*cfg, hostAlias, userRef)) > 1 {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return "", fmt.Errorf("saved login %q is shared; use update flags with --scope host or --scope shared in non-interactive mode", userRef)
		}
		var err error
		scope, err = promptLoginScope(reader, promptWriter(), *cfg, hostAlias, userRef, true)
		if err != nil {
			return "", err
		}
		if scope == "" {
			return userRef, nil
		}
	} else {
		shouldEdit, err := promptYesNo(reader, fmt.Sprintf("Edit saved SSH login %s", userRef), false)
		if err != nil {
			return "", err
		}
		if !shouldEdit {
			return userRef, nil
		}
	}

	userName, err := promptNonEmpty(reader, "SSH login username", userCfg.Name)
	if err != nil {
		return "", err
	}
	userCfg.Name = strings.TrimSpace(userName)

	auth, err := promptAuthConfig(reader, &userCfg.Auth)
	if err != nil {
		return "", err
	}
	userCfg.Auth = auth

	if scope == "host" {
		userRef = uniqueUserAlias(cfg.Users, hostAlias)
	}
	cfg.Users[userRef] = userCfg
	return userRef, nil
}
