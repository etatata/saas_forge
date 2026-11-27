package identity

import "saasforge.local/backend/internal/filevault"

var ErrAvatarUnavailable = filevault.ErrAvatarUnavailable

type AvatarStore = filevault.AvatarStore
type LocalAvatarStore = filevault.LocalAvatarStore

var NewLocalAvatarStore = filevault.NewLocalAvatarStore
