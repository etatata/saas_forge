package identity

import (
	"context"
	"io"
)

// AuthPort owns credential and session state. Callers cannot obtain the
// identity store or transaction runner through this interface.
type AuthPort interface {
	Login(context.Context, Domain, string, string, string, string) (Session, string, error)
	Authenticate(context.Context, Domain, string) (Session, error)
	Logout(context.Context, Domain, string) error
	Reauthenticate(context.Context, Session, string, string) error
	RequireFresh(context.Context, Session) error
	ChangePassword(context.Context, Session, string, string) error
}

// RegistrationPort owns invitation registration and its state transitions.
type RegistrationPort interface {
	IssueRegistrationInvite(context.Context, string) (RegistrationInvitation, error)
	RevokeRegistrationInvite(context.Context, string) error
	RegisterInvited(context.Context, string, string, string, string, string) (RegistrationResult, error)
}

// ProfilePort owns profile and avatar reads and writes for an authenticated
// merchant session.
type ProfilePort interface {
	GetProfile(context.Context, Session) (Profile, error)
	UpdateProfile(context.Context, Session, ProfileInput) (Profile, error)
	UploadAvatar(context.Context, Session, string, io.Reader) (Profile, error)
	ReadAvatar(context.Context, Session, string) ([]byte, error)
}

// AdminPort owns administrative account operations and permission changes.
type AdminPort interface {
	ListAdmins(context.Context, Session, string, int) (AdminAccountPage, error)
	GetAdmin(context.Context, Session, string) (AdminAccountDetail, error)
	ProvisionAdminAccount(context.Context, Session, string, []string, string) (AdminAccount, error)
	SetAdminPermissions(context.Context, Session, string, []string, string) (AdminAccount, error)
	SetAdminStatus(context.Context, Session, string, bool, string) (AdminAccount, error)
	ResendAdminActivation(context.Context, Session, string, string) (AdminAccount, error)
	StartAdminActivation(context.Context, string) (AdminActivation, error)
	CompleteAdminActivation(context.Context, string, string, string, string) error
}

// NotificationPort owns identity notification commands and the durable mail
// queue. Delivery itself remains an adapter concern.
type NotificationPort interface {
	RequestEmail(context.Context, Domain, string, string, ...string) error
	ConsumeEmail(context.Context, Domain, string, string, string) error
	ProcessMailBatch(context.Context) (int, error)
	HasMailSender() bool
}
