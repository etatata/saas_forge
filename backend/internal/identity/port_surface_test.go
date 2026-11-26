package identity

// These compile-time assertions keep the identity capability split explicit.
// Workspace receives an actor-bound capability through workspaceBoundary and
// never reaches the concrete Service directly.
var (
	_ AuthPort         = (*Service)(nil)
	_ RegistrationPort = (*Service)(nil)
	_ ProfilePort      = (*Service)(nil)
	_ AdminPort        = (*Service)(nil)
	_ NotificationPort = (*Service)(nil)
)
