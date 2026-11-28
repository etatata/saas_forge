package platformconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type SnapshotLoader func(context.Context, string, int64) (map[string]any, error)

type CurrentSnapshotLoader func(context.Context, string) (int64, map[string]any, error)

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

type RevisionPoller struct {
	Registry   *RuntimeRegistry
	Load       CurrentSnapshotLoader
	Namespaces []string
}

func NewRevisionPoller(registry *RuntimeRegistry, load CurrentSnapshotLoader, namespaces []string) *RevisionPoller {
	return &RevisionPoller{Registry: registry, Load: load, Namespaces: append([]string(nil), namespaces...)}
}

func (p *RevisionPoller) Refresh(ctx context.Context) error {
	if p == nil || p.Registry == nil || p.Load == nil {
		return ErrSnapshotBuild
	}
	var refreshErr error
	for _, namespace := range p.Namespaces {
		revision, payload, err := p.Load(ctx, namespace)
		if err != nil {
			refreshErr = errors.Join(refreshErr, err)
			continue
		}
		if revision < 1 {
			continue
		}
		current, ok := p.Registry.Get(namespace)
		if ok && current.Revision == revision {
			continue
		}
		if err := (RefreshCoordinator{Registry: p.Registry, Load: func(context.Context, string, int64) (map[string]any, error) {
			return payload, nil
		}}).Notify(ctx, namespace, revision); err != nil {
			refreshErr = errors.Join(refreshErr, err)
		}
	}
	return refreshErr
}

func (p *RevisionPoller) Run(ctx context.Context, interval time.Duration) {
	if p == nil || interval <= 0 {
		return
	}
	_ = p.Refresh(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = p.Refresh(ctx)
		}
	}
}

type QueryRower interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type PostgresSnapshotLoader struct{ DB QueryRower }

func (l PostgresSnapshotLoader) Load(ctx context.Context, namespace string) (int64, map[string]any, error) {
	if l.DB == nil || namespace == "" {
		return 0, nil, fmt.Errorf("configuration database is unavailable")
	}
	var revision int64
	var raw []byte
	err := l.DB.QueryRow(ctx, `
		SELECT c.revision, v.payload
		FROM platform_config_current c
		JOIN platform_config_versions v
		  ON v.id = c.version_id AND v.namespace = c.namespace AND v.revision = c.revision
		WHERE c.namespace = $1`, namespace).Scan(&revision, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0, nil, fmt.Errorf("decode %s configuration revision %d: %w", namespace, revision, err)
	}
	return revision, payload, nil
}
