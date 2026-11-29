package kernel

import (
	"regexp"
	"testing"
)

func TestPrimitivesDoNotLeakDomainState(t *testing.T) {
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(NewID()) {
		t.Fatal("NewID must return a UUIDv4")
	}
	actor := Actor{Domain: User, UserID: "u", WorkspaceID: "w"}
	if actor.Domain != User || actor.UserID == "" || actor.WorkspaceID == "" {
		t.Fatal("actor context should carry only opaque references")
	}
}
