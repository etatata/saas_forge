package filevault

import "context"

// ReadyFileVersion exposes immutable identity facts without object locations,
// a byte handle, or an authorization to read/deliver the content.
type ReadyFileVersion struct {
	WorkspaceID, FileID, VersionID, SHA256, Kind string
	ByteSize                                     int64
}
type VersionIdentityQueries interface {
	ReadyFileVersion(context.Context, string, string, string) (ReadyFileVersion, error)
}
