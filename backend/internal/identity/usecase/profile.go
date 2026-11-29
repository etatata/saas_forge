package usecase

import (
	"errors"

	"saasforge.local/backend/internal/identity/facts"
)

var (
	ErrProfileInvalid           = errors.New("profile request is invalid")
	ErrProfileForbidden         = errors.New("profile request is forbidden")
	ErrProfileNotFound          = errors.New("profile resource not found")
	ErrProfileAvatarUnavailable = errors.New("profile avatar storage unavailable")
)

type Profile = facts.Profile
type ProfileInput = facts.ProfileInput
