package aireadmodel

import (
	"context"
	"encoding/json"
	"time"

	"saasforge.local/backend/internal/ai"
)

func (s *callQueries) ListSubmittedAttempts(ctx context.Context, filter ai.SubmittedAttemptFilter, after *ai.AttemptListPosition, limit int) ([]ai.SubmittedAttemptListItem, error) {
	windows, err := json.Marshal(filter.Windows)
	if err != nil {
		return nil, err
	}
	var afterAt *time.Time
	var afterID string
	if after != nil {
		afterAt, afterID = &after.PreparedAt, after.ID
	}
	rows, err := s.tx.QueryContext(ctx, `WITH period AS MATERIALIZED (
		SELECT "From" AS lo,"Before" AS hi FROM jsonb_to_recordset($3::jsonb) AS windows("From" timestamptz,"Before" timestamptz)
	), candidates AS MATERIALIZED (
		SELECT a.id,a.workspace_id,a.run_id,a.job_id,a.provider,a.model,a.capability_code,a.attempt_number,
			a.account_ref,a.route_version_id,a.billing_unit_id,a.prepared_at,s.state,s.observed_at
		FROM ai_attempts a
		JOIN LATERAL (
			SELECT state,observed_at FROM ai_task_submission_sources
			WHERE workspace_id=a.workspace_id AND attempt_id=a.id
			ORDER BY sequence DESC LIMIT 1
		) s ON true
		WHERE a.prepared_at >= (SELECT min(lo) FROM period) AND a.prepared_at < (SELECT max(hi) FROM period)
		AND EXISTS(SELECT 1 FROM period WHERE a.prepared_at>=lo AND a.prepared_at<hi)
		AND ($1='' OR a.workspace_id=NULLIF($1,'')::uuid)
		AND ($2='' OR a.job_id=NULLIF($2,'')::uuid)
		AND ($4::timestamptz IS NULL OR (a.prepared_at,a.id)<($4,NULLIF($5,'')::uuid))
		ORDER BY a.prepared_at DESC,a.id DESC LIMIT $6
	)
	SELECT a.id::text,a.workspace_id::text,a.run_id::text,a.job_id::text,a.provider,a.model,a.capability_code,a.attempt_number,a.state,
		a.account_ref,a.route_version_id::text,COALESCE(x.external_id,''),a.billing_unit_id::text,a.prepared_at,transport.started_at,response.at,
		CASE WHEN a.state IN ('succeeded','failed','rejected') THEN a.observed_at END,
		u.attempt_id IS NOT NULL,COALESCE(u.input_tokens,0),COALESCE(u.output_tokens,0),COALESCE(u.image_count,0),
		COALESCE(u.video_seconds,0),COALESCE(u.video_count,0),COALESCE(u.resolution_tier,0),
		COALESCE(failure.http_status,0),COALESCE(failure.provider_state,'')
	FROM candidates a
	LEFT JOIN ai_attempt_external_ids x ON x.workspace_id=a.workspace_id AND x.attempt_id=a.id
	LEFT JOIN ai_native_usage u ON u.workspace_id=a.workspace_id AND u.attempt_id=a.id
	LEFT JOIN LATERAL (
		SELECT transport_started_at AS started_at
		FROM ai_attempt_evidence WHERE workspace_id=a.workspace_id AND attempt_id=a.id AND direction='response'
		AND transport_started_at IS NOT NULL
		AND (transport_state='response_received' OR (transport_state='transport_failed' AND provider_wait_state='pending'))
		ORDER BY sequence LIMIT 1
	) transport ON true
	LEFT JOIN LATERAL (
		SELECT COALESCE(e.transport_finished_at,e.observed_at) AS at FROM ai_attempt_evidence e
		WHERE e.workspace_id=a.workspace_id AND e.attempt_id=a.id
		AND (e.transport_state='response_received' AND e.direction IN ('response','poll') OR e.direction='callback')
		ORDER BY e.sequence LIMIT 1
	) response ON true
	LEFT JOIN LATERAL (
		SELECT e.http_status,e.provider_state FROM ai_attempt_evidence e
		WHERE e.workspace_id=a.workspace_id AND e.attempt_id=a.id AND a.state IN ('failed','rejected')
		AND (e.http_status>=400 OR e.provider_state IN ('FAILED','CANCELED'))
		ORDER BY e.sequence DESC LIMIT 1
	) failure ON true
	ORDER BY a.prepared_at DESC,a.id DESC`, filter.WorkspaceID, filter.JobID, windows, afterAt, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ai.SubmittedAttemptListItem, 0)
	for rows.Next() {
		var item ai.SubmittedAttemptListItem
		var usage ai.NativeUsage
		var hasUsage bool
		if err := rows.Scan(&item.ID, &item.WorkspaceID, &item.RunID, &item.JobID, &item.Provider, &item.Model, &item.Capability, &item.Number, &item.Status,
			&item.AccountRef, &item.RouteVersionID, &item.ExternalID, &item.BillingUnitID, &item.PreparedAt, &item.SubmittedAt, &item.FirstResponseAt, &item.FinishedAt,
			&hasUsage, &usage.InputTokens, &usage.OutputTokens, &usage.ImageCount, &usage.VideoSeconds, &usage.VideoCount, &usage.ResolutionTier,
			&item.ErrorHTTPStatus, &item.ErrorProviderState); err != nil {
			return nil, err
		}
		if hasUsage {
			item.Usage = &usage
		}
		item.PreparedAt = item.PreparedAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}
