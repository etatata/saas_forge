package creationstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
)

func (s *Store) FindVariantAction(ctx context.Context, wid, uid, key string) (creation.VariantTaskSet, bool, error) {
	var cid string
	err := s.tx.QueryRowContext(ctx, `SELECT confirmation_id::text FROM creation_variant_actions WHERE workspace_id=$1 AND actor_id=$2 AND business_key=$3`, wid, uid, key).Scan(&cid)
	if errors.Is(err, sql.ErrNoRows) {
		return creation.VariantTaskSet{}, false, nil
	}
	if err != nil {
		return creation.VariantTaskSet{}, false, err
	}
	return s.FindVariantSet(ctx, wid, cid)
}
func (s *Store) FindVariantSet(ctx context.Context, wid, cid string) (creation.VariantTaskSet, bool, error) {
	var out creation.VariantTaskSet
	var count int
	err := s.tx.QueryRowContext(ctx, `SELECT project_id::text,project_revision::text,request_id::text,parent_task_id::text,created_at,variant_count FROM creation_variant_sets WHERE workspace_id=$1 AND confirmation_id=$2`, wid, cid).Scan(&out.ProjectRef, &out.ProjectRevision, &out.RequestID, &out.ParentTaskID, &out.CreatedAt, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.WorkspaceID = wid
	out.ConfirmationID = cid
	out.CreatedAt = out.CreatedAt.UTC()
	out.Tasks = []creation.VariantTask{}
	rows, err := s.tx.QueryContext(ctx, `SELECT t.id::text,m.variant_key,t.created_at FROM creation_variant_members m JOIN creation_video_tasks t ON t.workspace_id=m.workspace_id AND t.id=m.video_task_id WHERE m.workspace_id=$1 AND m.confirmation_id=$2 ORDER BY m.variant_key COLLATE "C"`, wid, cid)
	if err != nil {
		return out, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var task creation.VariantTask
		if err := rows.Scan(&task.ID, &task.VariantKey, &task.CreatedAt); err != nil {
			return out, false, err
		}
		task.CreatedAt = task.CreatedAt.UTC()
		out.Tasks = append(out.Tasks, task)
	}
	if err := rows.Err(); err != nil {
		return out, false, err
	}
	if len(out.Tasks) != count {
		return creation.VariantTaskSet{}, false, identity.ErrConflict
	}
	return out, true, nil
}
func (s *Store) FindVariantTask(ctx context.Context, wid, parent, key string) (creation.VariantTask, bool, error) {
	var out creation.VariantTask
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,variant_key,created_at FROM creation_video_tasks WHERE workspace_id=$1 AND parent_task_id=$2 AND variant_key=$3 AND kind='variant'`, wid, parent, key).Scan(&out.ID, &out.VariantKey, &out.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return out, err == nil, err
}
func (s *Store) InsertVariantTask(ctx context.Context, set creation.VariantTaskSet, task creation.VariantTask) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_video_tasks(id,workspace_id,project_id,request_id,request_kind,kind,variant_key,parent_task_id,created_at,updated_at) VALUES($1,$2,$3,$4,'batch','variant',$5,$6,$7,$7)`, task.ID, set.WorkspaceID, set.ProjectRef, set.RequestID, task.VariantKey, set.ParentTaskID, task.CreatedAt)
	if err != nil {
		return err
	}
	return s.appendEvent(ctx, set.WorkspaceID, task.ID, "admitted", json.RawMessage(`{}`), task.CreatedAt)
}
func (s *Store) InsertVariantSet(ctx context.Context, uid string, set creation.VariantTaskSet) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_variant_sets(workspace_id,confirmation_id,project_id,project_revision,request_id,parent_task_id,created_by,created_at,variant_count) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, set.WorkspaceID, set.ConfirmationID, set.ProjectRef, set.ProjectRevision, set.RequestID, set.ParentTaskID, uid, set.CreatedAt, len(set.Tasks))
	if err != nil {
		return err
	}
	for _, task := range set.Tasks {
		if _, err := s.tx.ExecContext(ctx, `INSERT INTO creation_variant_members(workspace_id,confirmation_id,request_id,parent_task_id,variant_key,video_task_id) VALUES($1,$2,$3,$4,$5,$6)`, set.WorkspaceID, set.ConfirmationID, set.RequestID, set.ParentTaskID, task.VariantKey, task.ID); err != nil {
			return err
		}
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,variant_confirmation_id,occurred_at,recorded_at) VALUES($1,$2,$3,'variants_confirmed',$4,$5,$5)`, identity.NewID(), set.WorkspaceID, set.ParentTaskID, set.ConfirmationID, set.CreatedAt)
	return err
}
func (s *Store) InsertVariantAction(ctx context.Context, wid, uid, key, cid string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_variant_actions(workspace_id,actor_id,business_key,confirmation_id) VALUES($1,$2,$3,$4)`, wid, uid, key, cid)
	return err
}

var _ creation.VariantTaskStore = (*Store)(nil)
