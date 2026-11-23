package workspace

import "context"

// ExistenceReader provides an existence fact to an already authorized caller;
// it does not grant workspace membership or expose workspace details.
type ExistenceReader interface {
	WorkspaceExists(context.Context, string) (bool, error)
}
