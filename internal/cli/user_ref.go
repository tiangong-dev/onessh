package cli

import (
	"fmt"
	"sort"
	"strings"

	"onessh/internal/domain"
)

func sortedUserAliases(users map[string]domain.UserConfig) []string {
	aliases := make([]string, 0, len(users))
	for alias := range users {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	return aliases
}

func uniqueUserAlias(users map[string]domain.UserConfig, name string) string {
	base := normalizeUserAlias(name)
	if base == "" {
		base = "login"
	}
	alias := base
	for n := 2; ; n++ {
		if _, exists := users[alias]; !exists {
			return alias
		}
		alias = fmt.Sprintf("%s-%d", base, n)
	}
}

func normalizeUserAlias(input string) string {
	alias := strings.ToLower(strings.TrimSpace(input))
	if alias == "" {
		return ""
	}

	var b strings.Builder
	for _, r := range alias {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-_")
}
