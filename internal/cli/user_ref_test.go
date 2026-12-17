package cli

import (
	"reflect"
	"testing"

	"onessh/internal/domain"
)

func TestNormalizeUserAlias(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		" Ops_User ": "ops_user",
		"Web-01":     "web-01",
		"__bad__":    "bad",
		"??":         "",
	}

	for input, want := range cases {
		if got := normalizeUserAlias(input); got != want {
			t.Fatalf("normalizeUserAlias(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSortedUserAliases(t *testing.T) {
	t.Parallel()

	users := map[string]domain.UserConfig{
		"ops":  {Name: "ubuntu"},
		"dev":  {Name: "debian"},
		"root": {Name: "root"},
	}

	got := sortedUserAliases(users)
	want := []string{"dev", "ops", "root"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedUserAliases() = %v, want %v", got, want)
	}
}

func TestUniqueUserAlias(t *testing.T) {
	t.Parallel()

	users := map[string]domain.UserConfig{
		"ops":   {Name: "Ubuntu"},
		"ops-2": {Name: "debian"},
	}

	for input, want := range map[string]string{"ops": "ops-3", "???": "login", " Free ": "free"} {
		if got := uniqueUserAlias(users, input); got != want {
			t.Fatalf("uniqueUserAlias(%q) = %q, want %q", input, got, want)
		}
	}
}
