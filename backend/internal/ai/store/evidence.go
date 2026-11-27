package aistore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"saasforge.local/backend/internal/ai"
)

const evidenceColumns = `id::text,workspace_id::text,attempt_id::text,event_id::text,sequence,direction,observed_at,schema_version,policy_version,payload_state,metadata_bytes,digest,model,duration,resolution,watermark,prompt_present,media_count,http_status,external_id,request_id,provider_state,transport_state,transport_started_at,transport_finished_at,provider_wait_state,COALESCE(transport_call_id::text,'')`

type evidenceRow interface{ Scan(...any) error }

func scanEvidence(row evidenceRow) (ai.Evidence, error) {
	var item ai.Evidence
	var from, before sql.NullTime
	metadata := &item.Metadata
	err := row.Scan(&item.ID, &item.WorkspaceID, &item.AttemptID, &item.EventID, &item.Sequence, &item.Direction, &item.ObservedAt, &item.SchemaVersion, &item.PolicyVersion,
		&item.PayloadState, &item.MetadataBytes, &item.Digest, &metadata.Model, &metadata.Duration, &metadata.Resolution, &metadata.Watermark, &metadata.PromptPresent,
		&metadata.MediaCount, &metadata.HTTPStatus, &metadata.ExternalID, &metadata.RequestID, &metadata.ProviderState, &metadata.TransportState,
		&from, &before, &metadata.TransportTiming.AsyncState, &metadata.TransportCallID)
	item.ObservedAt = item.ObservedAt.UTC()
	if from.Valid && before.Valid {
		metadata.TransportTiming.From, metadata.TransportTiming.Before = from.Time.UTC(), before.Time.UTC()
	}
	return item, err
}

func (store *Store) FindEvidence(ctx context.Context, workspaceID, attemptID, eventID string) (ai.Evidence, bool, error) {
	item, err := scanEvidence(store.tx.QueryRowContext(ctx, `SELECT `+evidenceColumns+` FROM ai_attempt_evidence WHERE workspace_id=$1 AND attempt_id=$2 AND event_id=$3`, workspaceID, attemptID, eventID))
	if errors.Is(err, sql.ErrNoRows) {
		return ai.Evidence{}, false, nil
	}
	return item, err == nil, err
}

func (store *Store) NextEvidenceSequence(ctx context.Context, workspaceID, attemptID string) (int64, error) {
	var sequence int64
	err := store.tx.QueryRowContext(ctx, `SELECT COALESCE(max(sequence),0)+1 FROM ai_attempt_evidence WHERE workspace_id=$1 AND attempt_id=$2`, workspaceID, attemptID).Scan(&sequence)
	return sequence, err
}

func (store *Store) InsertEvidence(ctx context.Context, item ai.Evidence) error {
	metadata := item.Metadata
	var from, before *time.Time
	if !metadata.TransportTiming.IsZero() {
		from, before = &metadata.TransportTiming.From, &metadata.TransportTiming.Before
	}
	_, err := store.tx.ExecContext(ctx, `INSERT INTO ai_attempt_evidence(id,workspace_id,attempt_id,event_id,sequence,direction,observed_at,schema_version,policy_version,payload_state,metadata_bytes,digest,model,duration,resolution,watermark,prompt_present,media_count,http_status,external_id,request_id,provider_state,transport_state,transport_started_at,transport_finished_at,provider_wait_state,transport_call_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,NULLIF($27,'')::uuid)`,
		item.ID, item.WorkspaceID, item.AttemptID, item.EventID, item.Sequence, item.Direction, item.ObservedAt, item.SchemaVersion, item.PolicyVersion, item.PayloadState,
		item.MetadataBytes, item.Digest, metadata.Model, metadata.Duration, metadata.Resolution, metadata.Watermark, metadata.PromptPresent, metadata.MediaCount,
		metadata.HTTPStatus, metadata.ExternalID, metadata.RequestID, metadata.ProviderState, metadata.TransportState, from, before, metadata.TransportTiming.AsyncState, metadata.TransportCallID)
	return identityError(err)
}

var _ ai.EvidenceStore = (*Store)(nil)

func (store *Store) AttemptExists(ctx context.Context, workspaceID, attemptID string) (bool, error) {
	var found bool
	err := store.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_attempts WHERE workspace_id=$1 AND id=$2)`, workspaceID, attemptID).Scan(&found)
	return found, err
}

func (store *Store) AttemptEvidence(ctx context.Context, workspaceID, attemptID string, after int64, limit int) ([]ai.Evidence, error) {
	rows, err := store.tx.QueryContext(ctx, `SELECT `+evidenceColumns+` FROM ai_attempt_evidence WHERE workspace_id=$1 AND attempt_id=$2 AND sequence>$3 ORDER BY sequence LIMIT $4`, workspaceID, attemptID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ai.Evidence{}
	for rows.Next() {
		item, err := scanEvidence(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
