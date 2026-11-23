package catalogadminstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/identity"
	"errors"
	"time"
)

func (s *Store) InsertVerification(ctx context.Context, id string, in VerificationInput, actor string, now time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_catalog_verifications(id,object_kind,object_id,capability_code,provider,account_ref,region,model,request_id,external_id,input_spec,output_spec,recovery_spec,usage,cost,state,evidence_ref,verified_by,verified_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$19)`, id, in.ObjectKind, in.ObjectID, in.Capability, in.Provider, in.AccountRef, in.Region, in.Model, in.RequestID, in.ExternalID, in.InputSpec, in.OutputSpec, in.RecoverySpec, in.Usage, in.Cost, in.State, in.EvidenceRef, actor, now)
	return err
}
func (s *Store) ReadVerification(ctx context.Context, id string) (Verification, error) {
	var out Verification
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,object_kind,object_id::text,capability_code,provider,account_ref,region,model,request_id,external_id,input_spec,output_spec,recovery_spec,usage,cost,state,evidence_ref,verified_by::text,verified_at FROM platform_catalog_verifications WHERE id=$1`, id).Scan(&out.ID, &out.ObjectKind, &out.ObjectID, &out.Capability, &out.Provider, &out.AccountRef, &out.Region, &out.Model, &out.RequestID, &out.ExternalID, &out.InputSpec, &out.OutputSpec, &out.RecoverySpec, &out.Usage, &out.Cost, &out.State, &out.EvidenceRef, &out.VerifiedBy, &out.VerifiedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	out.VerifiedAt = out.VerifiedAt.UTC()
	return out, err
}
func (s *Store) ReadVerifications(ctx context.Context, capability string) ([]Verification, error) {
	out := []Verification{}
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text,object_kind,object_id::text,capability_code,provider,account_ref,region,model,request_id,external_id,input_spec,output_spec,recovery_spec,usage,cost,state,evidence_ref,verified_by::text,verified_at FROM platform_catalog_verifications WHERE capability_code=$1 ORDER BY verified_at DESC,id DESC LIMIT 100`, capability)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item Verification
		if err := rows.Scan(&item.ID, &item.ObjectKind, &item.ObjectID, &item.Capability, &item.Provider, &item.AccountRef, &item.Region, &item.Model, &item.RequestID, &item.ExternalID, &item.InputSpec, &item.OutputSpec, &item.RecoverySpec, &item.Usage, &item.Cost, &item.State, &item.EvidenceRef, &item.VerifiedBy, &item.VerifiedAt); err != nil {
			return nil, err
		}
		item.VerifiedAt = item.VerifiedAt.UTC()
		out = append(out, item)
	}
	return out, rows.Err()
}
func (s *Store) UpdateSkillStatus(ctx context.Context, id, status string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_skills SET status=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, id, status, at)
	return err
}
func (s *Store) ReadTemplateDependencies(ctx context.Context, skillID string) ([]TemplateDependency, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT ON (t.id) t.id::text,t.code,t.status,tv.version FROM platform_template_versions tv JOIN platform_templates t ON t.id=tv.template_id WHERE tv.skill_id=$1 AND tv.state='published' ORDER BY t.id,tv.version DESC`, skillID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateDependency{}
	for rows.Next() {
		var item TemplateDependency
		if err := rows.Scan(&item.ID, &item.Code, &item.Status, &item.Version); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
