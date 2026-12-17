package domain

import "strings"

type UserConfig struct {
	Name string     `yaml:"name"`
	Auth AuthConfig `yaml:"auth,omitempty"`
}

// ResolveUserAlias preserves existing store names before normalizing new input.
// A name such as ops.prod must never resolve to a different saved login opsprod.
func ResolveUserAlias(users map[string]UserConfig, input string) string {
	exact := strings.TrimSpace(input)
	if _, exists := users[exact]; exists {
		return exact
	}
	return NormalizeUserAlias(input)
}

func NormalizeUserAlias(input string) string {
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
