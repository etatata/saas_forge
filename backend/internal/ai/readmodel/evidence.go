package aireadmodel

import (
	"context"
	"database/sql"
	"encoding/json"

	"saasforge.local/backend/internal/ai"
	aistore "saasforge.local/backend/internal/ai/store"
)

func EvidenceQueries(transaction *sql.Tx) ai.EvidenceQueries {
	return aistore.New(transaction)
}

type callQueries struct {
	ai.EvidenceQueries
	tx *sql.Tx
}

func CallQueries(transaction *sql.Tx) *callQueries {
	return &callQueries{EvidenceQueries: EvidenceQueries(transaction), tx: transaction}
}

func (s *callQueries) MetadataCaptureStates(ctx context.Context, workspaceID, attemptID string, evidenceIDs []string) (map[string][]string, error) {
	states := make(map[string][]string)
	if len(evidenceIDs) == 0 {
		return states, nil
	}
	input, err := json.Marshal(evidenceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT evidence_id::text,state
		FROM ai_evidence_captures WHERE workspace_id=$1 AND attempt_id=$2
		AND evidence_id IN (SELECT value::uuid FROM jsonb_array_elements_text($3::jsonb))
		ORDER BY evidence_id::text,state`, workspaceID, attemptID, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		states[id] = append(states[id], state)
	}
	return states, rows.Err()
}
