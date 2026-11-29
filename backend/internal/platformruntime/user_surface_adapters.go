package platformruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/ai/catalog"
	"saasforge.local/backend/internal/credits"
	creditsstore "saasforge.local/backend/internal/credits/store"
	userapi "saasforge.local/backend/internal/httpapi/user"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/queue"
	subscriptionstore "saasforge.local/backend/internal/subscription/store"
	subscriptionusecase "saasforge.local/backend/internal/subscription/usecase"
	"saasforge.local/backend/internal/workspace"
)

type userCreditUsageAdapter struct {
	reader credits.UsageReader
}

func (a userCreditUsageAdapter) ReadCreditUsage(ctx context.Context, userID, workspaceID, fromDate, beforeDate, cursor string, limit int) (userapi.CreditUsage, error) {
	usage, err := a.reader.ReadCreditUsage(ctx, userID, workspaceID, fromDate, beforeDate, cursor, limit)
	return convertCreditUsage(usage), err
}

func (a userCreditUsageAdapter) ReadCredits(ctx context.Context, userID, workspaceID, cursor string, limit int) (userapi.CreditUsage, error) {
	usage, err := a.reader.ReadCredits(ctx, userID, workspaceID, cursor, limit)
	return convertCreditUsage(usage), err
}

func convertCreditUsage(value credits.Usage) userapi.CreditUsage {
	items := make([]userapi.CreditLedgerItem, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, userapi.CreditLedgerItem{
			ID: item.ID, Kind: item.Kind, Amount: item.Amount, PostedAt: item.PostedAt,
			OriginalEntryID: item.OriginalEntryID, OriginalAmount: item.OriginalAmount, OriginalPostedAt: item.OriginalPostedAt,
		})
	}
	return userapi.CreditUsage{
		WorkspaceID: value.WorkspaceID, TimeZone: value.TimeZone, FromDate: value.FromDate, BeforeDate: value.BeforeDate,
		ReadAt:  value.ReadAt,
		Wallet:  userapi.CreditWallet{Available: value.Wallet.Available, Reserved: value.Wallet.Reserved, RefundReserved: value.Wallet.RefundReserved},
		Summary: userapi.CreditSummary{Settled: value.Summary.Settled, Returned: value.Summary.Returned, Net: value.Summary.Net, TaskCount: value.Summary.TaskCount},
		Items:   items, NextCursor: value.NextCursor,
	}
}

type userSubscriptionAdapter struct {
	reader interface {
		GetForWorkspace(context.Context, string) (subscriptionusecase.Subscription, error)
	}
}

func (a userSubscriptionAdapter) GetSubscription(ctx context.Context, _ string, workspaceID string) (userapi.Subscription, error) {
	value, err := a.reader.GetForWorkspace(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return userapi.Subscription{}, userapi.ErrSurfaceNotFound
		}
		return userapi.Subscription{}, err
	}
	return userapi.Subscription{
		ID: value.ID, WorkspaceID: value.WorkspaceID, PlanKey: value.PlanKey, Status: value.Status,
		Provider: value.Provider, ProviderSubscriptionID: value.ProviderSubscriptionID, PeriodEnd: value.PeriodEnd,
	}, nil
}

type userCatalogAdapter struct {
	catalog catalog.Catalog
}

func (a userCatalogAdapter) ListPublishedSkills(_ context.Context, _ string, _ string, cursor string, limit int) (userapi.PublishedSkillPage, error) {
	items := a.publishedSkills()
	if cursor != "" {
		start := 0
		for index, item := range items {
			if item.SkillID == cursor {
				start = index + 1
				break
			}
		}
		items = items[start:]
	}
	if limit <= 0 {
		limit = 20
	}
	page := userapi.PublishedSkillPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		next := page.Items[len(page.Items)-1].SkillID
		page.NextCursor = &next
	}
	return page, nil
}

func (a userCatalogAdapter) GetPublishedSkill(_ context.Context, _ string, _ string, skillID string) (userapi.PublishedSkill, error) {
	for _, item := range a.publishedSkills() {
		if item.SkillID == skillID || item.Code == skillID {
			return item, nil
		}
	}
	return userapi.PublishedSkill{}, userapi.ErrSurfaceNotFound
}

func (a userCatalogAdapter) GetPublishedSkillVersion(_ context.Context, _ string, _ string, versionID string) (userapi.PublishedSkill, error) {
	for _, item := range a.publishedSkills() {
		if item.VersionID == versionID {
			return item, nil
		}
	}
	return userapi.PublishedSkill{}, userapi.ErrSurfaceNotFound
}

func (a userCatalogAdapter) publishedSkills() []userapi.PublishedSkill {
	capabilities := append([]catalog.Capability(nil), a.catalog.Capabilities...)
	sort.Slice(capabilities, func(left, right int) bool { return capabilities[left].Key < capabilities[right].Key })
	items := make([]userapi.PublishedSkill, 0, len(capabilities))
	for _, capability := range capabilities {
		if !capability.Active {
			continue
		}
		items = append(items, publishedSkillForCapability(capability))
	}
	return items
}

func publishedSkillForCapability(capability catalog.Capability) userapi.PublishedSkill {
	id := "capability:" + capability.Key
	return userapi.PublishedSkill{
		SkillID: id, Code: capability.Key, VersionID: id + ":v1", Version: 1,
		Workflow: "direct", Capabilities: []string{capability.Key}, Locales: []map[string]any{}, PublishedAt: time.Unix(0, 0).UTC(),
	}
}

type userAIRunAdapter struct {
	pool    *pgxpool.Pool
	credits *creditsstore.Store
}

func (a *userAIRunAdapter) StartAIRun(ctx context.Context, _ string, request userapi.AIRunStartRequest) (userapi.AIRun, error) {
	if a == nil || a.pool == nil || a.credits == nil {
		return userapi.AIRun{}, errors.New("AI execution dependencies are required")
	}
	if request.WorkspaceID == "" || request.Capability == "" || request.Credits <= 0 || request.IdempotencyKey == "" {
		return userapi.AIRun{}, kernel.ErrInvalid
	}
	input := request.Input
	if len(input) == 0 {
		input = []byte(`{}`)
	}
	if !json.Valid(input) {
		return userapi.AIRun{}, kernel.ErrInvalid
	}
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return userapi.AIRun{}, userapi.ErrSurfaceNotFound
		}
		return userapi.AIRun{}, err
	}
	defer tx.Rollback(ctx)
	var restricted bool
	if err := tx.QueryRow(ctx, `SELECT restricted_at IS NOT NULL FROM workspaces WHERE id = $1::uuid FOR SHARE`, request.WorkspaceID).Scan(&restricted); errors.Is(err, pgx.ErrNoRows) {
		return userapi.AIRun{}, userapi.ErrSurfaceNotFound
	} else if err != nil {
		return userapi.AIRun{}, err
	}
	if restricted {
		return userapi.AIRun{}, workspace.ErrWorkspaceRestricted
	}
	reservationKey := "ai:" + request.IdempotencyKey
	metadata, _ := json.Marshal(map[string]string{"capability": request.Capability})
	if _, err := a.credits.Reserve(ctx, tx, request.WorkspaceID, request.Credits, reservationKey, metadata); err != nil {
		return userapi.AIRun{}, err
	}
	var runID string
	var providerKey string
	var status string
	if err := tx.QueryRow(ctx, `
		SELECT r.id::text, p.key, r.status
		FROM ai_runs r JOIN ai_providers p ON p.id = r.provider_id
		WHERE r.workspace_id = $1::uuid AND r.idempotency_key = $2`, request.WorkspaceID, request.IdempotencyKey).
		Scan(&runID, &providerKey, &status); err == nil {
		if err := tx.Commit(ctx); err != nil {
			return userapi.AIRun{}, err
		}
		return userapi.AIRun{ID: runID, WorkspaceID: request.WorkspaceID, Status: userapi.AIRunStatus(status), Provider: providerKey, Credits: fmt.Sprintf("%d", request.Credits)}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return userapi.AIRun{}, err
	}
	providerFilter := strings.TrimSpace(request.Provider)
	query := `
		SELECT c.id::text, p.id::text, p.key
		FROM ai_capabilities c
		JOIN ai_routes r ON r.capability_id = c.id
		JOIN ai_providers p ON p.id = r.provider_id
		WHERE c.key = $1 AND c.active AND p.enabled`
	args := []any{request.Capability}
	if providerFilter != "" {
		query += " AND p.key = $2"
		args = append(args, providerFilter)
	}
	query += " ORDER BY r.priority ASC, p.key ASC LIMIT 1"
	var capabilityID, providerID string
	if err := tx.QueryRow(ctx, query, args...).Scan(&capabilityID, &providerID, &providerKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return userapi.AIRun{}, errors.New("AI capability is unavailable")
		}
		return userapi.AIRun{}, err
	}
	runID = kernel.NewID()
	if err := tx.QueryRow(ctx, `
		INSERT INTO ai_runs (id, workspace_id, capability_id, provider_id, idempotency_key, status, input)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, 'queued', $6::jsonb)
		RETURNING id::text`, runID, request.WorkspaceID, capabilityID, providerID, request.IdempotencyKey, input).Scan(&runID); err != nil {
		return userapi.AIRun{}, err
	}
	argsJSON, _ := json.Marshal(queue.AIJobArgs{RunID: runID})
	if _, err := tx.Exec(ctx, `
		INSERT INTO river_job (state, max_attempts, scheduled_at, priority, args, kind, metadata, queue, tags)
		VALUES ('available', 25, now(), 1, $1::jsonb, 'ai.run', '{}'::jsonb, 'default', '{}'::varchar[])`, argsJSON); err != nil {
		return userapi.AIRun{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return userapi.AIRun{}, err
	}
	return userapi.AIRun{ID: runID, WorkspaceID: request.WorkspaceID, Status: userapi.AIRunStatus("queued"), Provider: providerKey, Credits: fmt.Sprintf("%d", request.Credits)}, nil
}

func (a *userAIRunAdapter) GetAIRun(ctx context.Context, _ string, workspaceID, runID string) (userapi.AIRun, error) {
	if a == nil || a.pool == nil {
		return userapi.AIRun{}, errors.New("AI execution dependencies are required")
	}
	return readAIRun(ctx, a.pool, workspaceID, runID)
}

func (a *userAIRunAdapter) ListAIRuns(ctx context.Context, _ string, workspaceID, cursor string, limit int) (userapi.AIRunPage, error) {
	if a == nil || a.pool == nil {
		return userapi.AIRunPage{}, errors.New("AI execution dependencies are required")
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := a.pool.Query(ctx, `
		SELECT r.id::text, r.workspace_id::text, r.status, COALESCE(p.key, ''), COALESCE(attempt.provider_request_id, '')
		FROM ai_runs r
		LEFT JOIN ai_providers p ON p.id = r.provider_id
		LEFT JOIN LATERAL (SELECT provider_request_id FROM ai_attempts WHERE run_id = r.id ORDER BY created_at DESC LIMIT 1) attempt ON true
		WHERE r.workspace_id = $1::uuid AND ($2 = '' OR r.id::text < $2)
		ORDER BY r.created_at DESC, r.id DESC LIMIT $3`, workspaceID, cursor, limit+1)
	if err != nil {
		return userapi.AIRunPage{}, err
	}
	defer rows.Close()
	page := userapi.AIRunPage{Items: make([]userapi.AIRun, 0, limit)}
	for rows.Next() {
		var item userapi.AIRun
		var status, provider, providerRunID string
		if err := rows.Scan(&item.ID, &item.WorkspaceID, &status, &provider, &providerRunID); err != nil {
			return userapi.AIRunPage{}, err
		}
		item.Status, item.Provider, item.ProviderRunID = userapi.AIRunStatus(status), provider, providerRunID
		if len(page.Items) < limit {
			page.Items = append(page.Items, item)
		} else if page.NextCursor == nil {
			next := item.ID
			page.NextCursor = &next
		}
	}
	return page, rows.Err()
}

func readAIRun(ctx context.Context, pool *pgxpool.Pool, workspaceID, runID string) (userapi.AIRun, error) {
	var item userapi.AIRun
	var status, provider, providerRunID string
	err := pool.QueryRow(ctx, `
		SELECT r.id::text, r.workspace_id::text, r.status, COALESCE(p.key, ''), COALESCE(attempt.provider_request_id, '')
		FROM ai_runs r
		LEFT JOIN ai_providers p ON p.id = r.provider_id
		LEFT JOIN LATERAL (SELECT provider_request_id FROM ai_attempts WHERE run_id = r.id ORDER BY created_at DESC LIMIT 1) attempt ON true
		WHERE r.id = $1::uuid AND r.workspace_id = $2::uuid`, runID, workspaceID).
		Scan(&item.ID, &item.WorkspaceID, &status, &provider, &providerRunID)
	if err != nil {
		return userapi.AIRun{}, err
	}
	item.Status, item.Provider, item.ProviderRunID = userapi.AIRunStatus(status), provider, providerRunID
	return item, nil
}

var _ userapi.SubscriptionSurface = userSubscriptionAdapter{}
var _ userapi.CatalogSurface = userCatalogAdapter{}
var _ userapi.CatalogListSurface = userCatalogAdapter{}
var _ userapi.AIRunSurface = (*userAIRunAdapter)(nil)
var _ userapi.AIRunListSurface = (*userAIRunAdapter)(nil)
var _ interface {
	GetForWorkspace(context.Context, string) (subscriptionusecase.Subscription, error)
} = (*subscriptionstore.Store)(nil)
