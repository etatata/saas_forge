package platformstore

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/platformconfig"
)

func TestAIProviderConcurrentPublicationAndAudit(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	m := NewPostgresManager(pool, platformconfig.NewRegistry())
	require.NoError(t, m.ConfigureAI(bytes.Repeat([]byte{43}, 32)))
	probes := 0
	m.SetAIProbe(func(context.Context, string, string) error { probes++; return nil })
	const ns = "ai-replicate"
	const actor = "11111111-1111-4111-8111-111111111111"
	type outcome struct {
		draft int64
		err   error
	}
	versions := make([]int64, 2)
	for i := range versions {
		d, err := m.SaveDraft(ctx, ns, map[string]any{"api_key": "test-only-audit-value"}, actor, "prepare", fmt.Sprintf("draft-%d", i))
		require.NoError(t, err)
		probeKey := fmt.Sprintf("probe-%d", i)
		require.NoError(t, m.ProbeAIRequest(ctx, ns, d.Revision, actor, probeKey))
		require.NoError(t, m.ProbeAIRequest(ctx, ns, d.Revision, actor, probeKey))
		versions[i] = d.Revision
	}
	require.Equal(t, 2, probes, "each distinct request contacts the provider once")
	require.ErrorIs(t, m.ProbeAIRequest(ctx, ns, versions[1], actor, "probe-0"), platformconfig.ErrIdempotency)
	start := make(chan struct{})
	done := make(chan outcome, 2)
	publish := func(v int64, key string) (platformconfig.Version, error) {
		return m.Publish(ctx, ns, v, 0, actor, "approved", key)
	}
	for _, v := range versions {
		go func(rev int64) {
			<-start
			_, err := publish(rev, fmt.Sprintf("publish-%d", rev))
			done <- outcome{rev, err}
		}(v)
	}
	close(start)
	var winner, loser int64
	for range versions {
		r := <-done
		if r.err == nil {
			winner = r.draft
		} else {
			require.ErrorIs(t, r.err, platformconfig.ErrRevisionConflict)
			loser = r.draft
		}
	}
	require.Positive(t, winner)
	require.Positive(t, loser)
	key := fmt.Sprintf("publish-%d", winner)
	replayed, err := publish(winner, key)
	require.NoError(t, err)
	require.Equal(t, winner, replayed.Revision)
	var count int
	var auditJSON string
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), jsonb_agg(to_jsonb(a))::text FROM platform_config_audit_events a WHERE namespace=$1 AND action='publish'`, ns).Scan(&count, &auditJSON))
	require.Equal(t, 1, count)
	require.Contains(t, auditJSON, actor)
	require.Contains(t, auditJSON, "approved")
	require.NotContains(t, auditJSON, "test-only-audit-value")
	_, err = publish(loser, key)
	require.Error(t, err, "a receipt may only replay its own draft")
}
