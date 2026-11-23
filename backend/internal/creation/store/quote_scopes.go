package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"errors"
)

func (s *Store) ReadQuoteProjectContext(ctx context.Context, wid, project string) (creation.QuoteProjectContext, error) {
	out := creation.QuoteProjectContext{Tasks: []creation.QuoteTaskScope{}}
	rows, err := s.tx.QueryContext(ctx, `SELECT t.request_id::text,t.id::text,t.status,COALESCE(c.id::text,''),COALESCE(c.stage,'')
 FROM creation_video_tasks t LEFT JOIN creation_stages h ON h.workspace_id=t.workspace_id AND h.video_task_id=t.id
 LEFT JOIN creation_confirmations c ON c.workspace_id=h.workspace_id AND c.id=h.current_confirmation_id AND c.superseded_at IS NULL
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND NOT EXISTS(SELECT 1 FROM creation_task_events e WHERE e.workspace_id=t.workspace_id AND e.video_task_id=t.id AND e.kind='platform_repair_admitted')
 ORDER BY t.id,h.stage LIMIT 10001`, wid, project)
	if err != nil {
		return out, err
	}
	count := 0
	for rows.Next() {
		var task creation.QuoteTaskScope
		var intent creation.QuoteIntentScope
		if err = rows.Scan(&task.RequestID, &task.VideoTaskID, &task.Status, &intent.ConfirmationID, &intent.Stage); err != nil {
			rows.Close()
			return out, err
		}
		count++
		if count > 10000 {
			rows.Close()
			return out, creation.ErrUnavailable
		}
		if len(out.Tasks) == 0 || out.Tasks[len(out.Tasks)-1].VideoTaskID != task.VideoTaskID {
			out.Tasks = append(out.Tasks, task)
		}
		if intent.ConfirmationID != "" {
			last := &out.Tasks[len(out.Tasks)-1]
			last.Intents = append(last.Intents, intent)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	err = s.tx.QueryRowContext(ctx, `SELECT document->>'revision',document->>'digest' FROM creation_storyboard_documents WHERE workspace_id=$1 AND project_id=$2 AND document->>'confirmed'='true'`, wid, project).Scan(&out.DocumentRevision, &out.DocumentDigest)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return out, err
}
