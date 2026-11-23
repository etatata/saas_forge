package workspace

import "testing"

func TestGrantRoleRespectsManagerBoundary(t *testing.T) {
	for _, item := range []struct {
		actor, target string
		allowed       bool
	}{
		{"owner", "owner", true}, {"owner", "admin", true}, {"owner", "member", true},
		{"admin", "member", true}, {"admin", "owner", false}, {"admin", "admin", false},
		{"member", "member", false}, {"", "member", false}, {"owner", "superuser", false},
	} {
		if got := CanGrantRole(item.actor, item.target); got != item.allowed {
			t.Errorf("actor %q grants %q = %v, want %v", item.actor, item.target, got, item.allowed)
		}
	}
}
