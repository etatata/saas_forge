package mediastore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Store) LockAssessmentVersion(ctx context.Context, wid, id string) (media.WorkVersion, error) {
	v, found, err := scanVersion(s.tx.QueryRowContext(ctx, `SELECT `+versionColumns+versionFrom+` WHERE v.workspace_id=$1 AND v.id=$2 FOR SHARE OF v`, wid, id))
	if err == nil && !found {
		err = kernel.ErrNotFound
	}
	return v, err
}
func (s *Store) FindAssessmentHead(ctx context.Context, wid, version, stream string) (media.AssessmentHead, bool, error) {
	var h media.AssessmentHead
	err := s.tx.QueryRowContext(ctx, `SELECT e.state,e.id::text,e.reason_code,e.reason_class,e.policy_ref,h.revision FROM work_version_axis_heads h JOIN work_version_assessment_events e ON e.workspace_id=h.workspace_id AND e.id=h.event_id WHERE h.workspace_id=$1 AND h.work_version_id=$2 AND h.stream=$3`, wid, version, stream).Scan(&h.State, &h.EventID, &h.ReasonCode, &h.ReasonClass, &h.PolicyRef, &h.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return media.AssessmentHead{}, false, nil
	}
	return h, err == nil, err
}

const assessmentColumns = `id::text,workspace_id::text,work_version_id::text,stream,revision,action_id::text,state,reason_code,reason_class,actor_domain,actor_key,file_id::text,file_version_id::text,file_sha256,spec_digest,evidence_id::text,evidence_digest,policy_ref,COALESCE(technical_result_id::text,''),occurred_at,recorded_at`

func scanAssessment(row *sql.Row) (media.AssessmentEvent, bool, error) {
	var e media.AssessmentEvent
	var actor string
	err := row.Scan(&e.ID, &e.WorkspaceID, &e.Input.WorkVersionID, &e.Input.Stream, &e.Revision, &e.Input.ActionID, &e.Input.State, &e.Input.ReasonCode, &e.ReasonClass, &e.Actor.Domain, &actor, &e.Input.FileID, &e.Input.FileVersionID, &e.Input.FileSHA256, &e.Evidence.SpecDigest, &e.Input.EvidenceID, &e.Evidence.EvidenceDigest, &e.Evidence.PolicyRef, &e.Evidence.TechnicalResultID, &e.Evidence.OccurredAt, &e.RecordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return media.AssessmentEvent{}, false, nil
	}
	if err != nil {
		return media.AssessmentEvent{}, false, err
	}
	if e.Actor.Domain == "system" {
		e.Actor.ProducerRef = actor
	} else {
		e.Actor.ID = actor
	}
	e.Input.ExpectedRevision = e.Revision - 1
	e.Evidence.WorkVersionID = e.Input.WorkVersionID
	e.Evidence.FileID = e.Input.FileID
	e.Evidence.FileVersionID = e.Input.FileVersionID
	e.Evidence.FileSHA256 = e.Input.FileSHA256
	e.Evidence.Stream = e.Input.Stream
	e.Evidence.State = e.Input.State
	e.Evidence.EvidenceID = e.Input.EvidenceID
	e.Evidence.ExpectedRevision = e.Input.ExpectedRevision
	e.Evidence.OccurredAt = e.Evidence.OccurredAt.UTC()
	e.RecordedAt = e.RecordedAt.UTC()
	return e, true, nil
}
func (s *Store) FindAssessmentAction(ctx context.Context, wid string, actor media.AssessmentActor, action string) (media.AssessmentEvent, bool, error) {
	key := actor.ID
	if actor.Domain == "system" {
		key = actor.ProducerRef
	}
	return scanAssessment(s.tx.QueryRowContext(ctx, `SELECT `+assessmentColumns+` FROM work_version_assessment_events WHERE workspace_id=$1 AND actor_domain=$2 AND actor_key=$3 AND action_id=$4`, wid, actor.Domain, key, action))
}
func (s *Store) FindTechnicalAssessment(ctx context.Context, wid, result string) (media.AssessmentEvent, bool, error) {
	return scanAssessment(s.tx.QueryRowContext(ctx, `SELECT `+assessmentColumns+` FROM work_version_assessment_events WHERE workspace_id=$1 AND technical_result_id=$2`, wid, result))
}
func assessmentWriteError(err error) error {
	var p *pgconn.PgError
	if errors.As(err, &p) && p.Code == "23505" {
		return kernel.ErrConflict
	}
	return err
}
func (s *Store) InsertAssessmentEvent(ctx context.Context, e media.AssessmentEvent) error {
	var admin, merchant, producer, result any
	switch e.Actor.Domain {
	case "admin":
		admin = e.Actor.ID
	case "merchant":
		merchant = e.Actor.ID
	case "system":
		producer = e.Actor.ProducerRef
	}
	if e.Evidence.TechnicalResultID != "" {
		result = e.Evidence.TechnicalResultID
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_version_assessment_events(id,workspace_id,work_version_id,stream,revision,action_id,state,reason_code,reason_class,actor_domain,admin_actor_id,merchant_actor_id,producer_ref,file_id,file_version_id,file_sha256,spec_digest,evidence_id,evidence_digest,policy_ref,technical_result_id,occurred_at,recorded_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`, e.ID, e.WorkspaceID, e.Input.WorkVersionID, e.Input.Stream, e.Revision, e.Input.ActionID, e.Input.State, e.Input.ReasonCode, e.ReasonClass, e.Actor.Domain, admin, merchant, producer, e.Input.FileID, e.Input.FileVersionID, e.Input.FileSHA256, e.Evidence.SpecDigest, e.Input.EvidenceID, e.Evidence.EvidenceDigest, e.Evidence.PolicyRef, result, e.Evidence.OccurredAt, e.RecordedAt)
	return assessmentWriteError(err)
}
func (s *Store) AdvanceAssessmentHead(ctx context.Context, e media.AssessmentEvent, previous int64) error {
	var res sql.Result
	var err error
	if previous == 0 {
		res, err = s.tx.ExecContext(ctx, `INSERT INTO work_version_axis_heads(workspace_id,work_version_id,stream,revision,event_id) VALUES($1,$2,$3,$4,$5)`, e.WorkspaceID, e.Input.WorkVersionID, e.Input.Stream, e.Revision, e.ID)
	} else {
		res, err = s.tx.ExecContext(ctx, `UPDATE work_version_axis_heads SET revision=$4,event_id=$5 WHERE workspace_id=$1 AND work_version_id=$2 AND stream=$3 AND revision=$6`, e.WorkspaceID, e.Input.WorkVersionID, e.Input.Stream, e.Revision, e.ID, previous)
	}
	if err != nil {
		return assessmentWriteError(err)
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return kernel.ErrConflict
	}
	return err
}
func (s *Store) AppendAssessmentOutbox(ctx context.Context, e media.AssessmentEvent) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_version_assessment_outbox(workspace_id,work_version_id,stream,revision,event_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6)`, e.WorkspaceID, e.Input.WorkVersionID, e.Input.Stream, e.Revision, e.ID, e.RecordedAt)
	return err
}

var _ media.AssessmentStore = (*Store)(nil)
