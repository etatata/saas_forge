package platformconfig

import "context"

type SnapshotLoader func(context.Context, string, int64) (map[string]any, error)

// RefreshCoordinator gives LISTEN/NOTIFY and polling the same refresh semantics.
type RefreshCoordinator struct {
	Registry *RuntimeRegistry
	Load     SnapshotLoader
}

func (c RefreshCoordinator) Notify(ctx context.Context, namespace string, revision int64) error {
	if c.Registry == nil || c.Load == nil {
		return ErrSnapshotBuild
	}
	payload, err := c.Load(ctx, namespace, revision)
	if err != nil {
		return err
	}
	return c.Registry.Replace(namespace, revision, payload)
}
