package catalogadminstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type TierModelDraft = facts.TierModelDraft
type TierConfigDraft = facts.TierConfigDraft
type TierRelease = facts.TierRelease
type PackagePriceDraft = facts.PackagePriceDraft
type PackagePrice = facts.PackagePrice
type MarginCheck = facts.MarginCheck
type MissingItem = facts.MissingItem

func (s *Store) ReadTierRelease(ctx context.Context, id string) (TierRelease, error) {
	var out TierRelease
	var revision int64
	err := s.tx.QueryRowContext(ctx, `SELECT r.id::text,r.capability_id::text,r.tier_id::text,t.revision,r.tier_version_id::text,r.price_version_id::text,r.state,c.code,cv.name,cv.spec,t.code,tv.name,tv.spec,pv.credits_per_unit::text,pv.unit,r.created_at,r.published_at FROM platform_tier_releases r JOIN platform_capabilities c ON c.id=r.capability_id JOIN platform_capability_versions cv ON cv.id=r.capability_version_id JOIN platform_capability_tiers t ON t.id=r.tier_id JOIN platform_capability_tier_versions tv ON tv.id=r.tier_version_id JOIN platform_tier_price_versions pv ON pv.id=r.price_version_id WHERE r.id=$1`, id).Scan(&out.ID, &out.CapabilityID, &out.TierID, &revision, &out.TierVersionID, &out.PriceVersionID, &out.State, &out.Draft.CapabilityCode, &out.Draft.CapabilityName, &out.Draft.CapabilitySpec, &out.Draft.TierCode, &out.Draft.TierName, &out.Draft.TierSpec, &out.Draft.CreditsPerUnit, &out.Draft.Unit, &out.CreatedAt, &out.PublishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	out.CreatedAt = out.CreatedAt.UTC()
	if out.PublishedAt != nil {
		at := out.PublishedAt.UTC()
		out.PublishedAt = &at
	}
	out.Revision = strconv.FormatInt(revision, 10)
	out.Draft.Models = []TierModelDraft{}
	out.Missing = []MissingItem{}
	rows, err := s.tx.QueryContext(ctx, `SELECT a.provider,a.model,rv.account_ref,rv.region,av.priority,COALESCE(m.verification_id::text,'') FROM platform_tier_release_models m JOIN platform_model_tier_assignment_versions av ON av.id=m.assignment_version_id JOIN platform_model_tier_assignments a ON a.id=av.assignment_id JOIN platform_route_versions rv ON rv.id=m.route_version_id WHERE m.release_id=$1 ORDER BY av.priority,a.provider,a.model`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var m TierModelDraft
		if err := rows.Scan(&m.Provider, &m.Model, &m.AccountRef, &m.Region, &m.Priority, &m.VerificationID); err != nil {
			return out, err
		}
		out.Draft.Models = append(out.Draft.Models, m)
	}
	return out, rows.Err()
}
func (s *Store) ReadTierIdentity(ctx context.Context, id string) (facts.TierIdentity, error) {
	var out facts.TierIdentity
	err := s.tx.QueryRowContext(ctx, `SELECT t.revision,c.code,t.code FROM platform_capability_tiers t JOIN platform_capabilities c ON c.id=t.capability_id WHERE t.id=$1`, id).Scan(&out.Revision, &out.CapabilityCode, &out.TierCode)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) TierCodeExists(ctx context.Context, cap, code string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_capability_tiers t JOIN platform_capabilities c ON c.id=t.capability_id WHERE c.code=$1 AND t.code=$2)`, cap, code).Scan(&exists)
	return exists, err
}
func (s *Store) InsertTierRelease(ctx context.Context, id string, cap, tier, price facts.VersionRef, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_tier_releases(id,capability_id,capability_version_id,capability_revision,tier_id,tier_version_id,price_version_id,created_by,created_at)VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, cap.ID, cap.VersionID, cap.Revision, tier.ID, tier.VersionID, price.VersionID, actor, at)
	return err
}
func (s *Store) VerificationExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_catalog_verifications WHERE id=$1)`, id).Scan(&exists)
	return exists, err
}
func (s *Store) AttachReleaseModel(ctx context.Context, id, assignment, route, verification string) error {
	var evidence any
	if verification != "" {
		evidence = verification
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_tier_release_models(release_id,assignment_version_id,route_version_id,verification_id) VALUES($1,$2,$3,$4)`, id, assignment, route, evidence)
	return err
}
func (s *Store) ReadCostEvidence(ctx context.Context, id string, capabilitySpec, tierSpec json.RawMessage) (facts.CostEvidence, bool, error) {
	var out facts.CostEvidence
	err := s.tx.QueryRowContext(ctx, `SELECT cost,object_id::text,object_kind,state,capability_code,provider,model,account_ref,region,COALESCE(input_spec @> $2::jsonb,false),COALESCE(output_spec @> $2::jsonb,false),COALESCE(input_spec @> $3::jsonb,false),COALESCE(output_spec @> $3::jsonb,false) FROM platform_catalog_verifications WHERE id=$1`, id, capabilitySpec, tierSpec).Scan(&out.Cost, &out.TargetID, &out.Kind, &out.State, &out.Capability, &out.Provider, &out.Model, &out.AccountRef, &out.Region, &out.InputCapabilityContains, &out.OutputCapabilityContains, &out.InputTierContains, &out.OutputTierContains)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}

func (s *Store) RouteEvidenceMatches(ctx context.Context, release, verification, target string) (bool, error) {
	var matches bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_tier_release_models rm JOIN platform_route_versions rv ON rv.id=rm.route_version_id WHERE rm.release_id=$1 AND rm.verification_id=$2 AND ($3::uuid=rv.id OR $3::uuid=rv.route_id))`, release, verification, target).Scan(&matches)
	return matches, err
}
func readIDs(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
func (s *Store) ReadLatestReleaseIDs(ctx context.Context) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT ON(r.tier_id) r.id::text FROM platform_tier_releases r JOIN platform_capability_tier_versions tv ON tv.id=r.tier_version_id ORDER BY r.tier_id,tv.version DESC`)
	if err != nil {
		return nil, err
	}
	return readIDs(rows)
}
func (s *Store) ReadPublishedReleaseID(ctx context.Context, tier string) (string, bool, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `SELECT r.id::text FROM platform_tier_releases r JOIN platform_capability_tiers t ON t.id=r.tier_id AND t.published_version_id=r.tier_version_id WHERE r.tier_id=$1 AND r.state='published'`, tier).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}
func (s *Store) ReadTierHistoryIDs(ctx context.Context, tier string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT r.id::text FROM platform_tier_releases r JOIN platform_capability_tier_versions tv ON tv.id=r.tier_version_id WHERE r.tier_id=$1 ORDER BY tv.version DESC LIMIT 50`, tier)
	if err != nil {
		return nil, err
	}
	return readIDs(rows)
}
func (s *Store) LockCapabilityPublication(ctx context.Context, id string) (facts.CapabilityPublication, error) {
	var out facts.CapabilityPublication
	err := s.tx.QueryRowContext(ctx, `SELECT revision,published_version_id::text FROM platform_capabilities WHERE id=$1 FOR UPDATE`, id).Scan(&out.Revision, &out.PublishedID)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) ReadReleaseCapability(ctx context.Context, id string) (facts.VersionRef, error) {
	var out facts.VersionRef
	err := s.tx.QueryRowContext(ctx, `SELECT capability_revision,capability_version_id::text FROM platform_tier_releases WHERE id=$1`, id).Scan(&out.Revision, &out.VersionID)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) ReadSharedCapabilityFacts(ctx context.Context, cap, tier string, spec json.RawMessage) (bool, bool, error) {
	var others, matches bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_capability_tiers WHERE capability_id=$1 AND id<>$2 AND status='active' AND published_version_id IS NOT NULL),EXISTS(SELECT 1 FROM platform_capabilities c JOIN platform_capability_versions v ON v.id=c.published_version_id WHERE c.id=$1 AND v.spec=$3::jsonb)`, cap, tier, spec).Scan(&others, &matches)
	return others, matches, err
}
func (s *Store) LockTierRevision(ctx context.Context, tier string) (int64, error) {
	var rev int64
	err := s.tx.QueryRowContext(ctx, `SELECT revision FROM platform_capability_tiers WHERE id=$1 FOR UPDATE`, tier).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return rev, err
}
func (s *Store) LockTierRoutingAndPrices(ctx context.Context, tier string) error {
	for _, q := range []string{`SELECT id FROM platform_routes WHERE tier_id=$1 ORDER BY id FOR UPDATE`, `SELECT id FROM platform_tier_prices WHERE tier_id=$1 ORDER BY id FOR UPDATE`} {
		rows, err := s.tx.QueryContext(ctx, q, tier)
		if err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ReadCurrentTierPrice(ctx context.Context, tier string) (facts.CurrentTierPrice, error) {
	var out facts.CurrentTierPrice
	err := s.tx.QueryRowContext(ctx, `SELECT p.published_version_id::text,v.credits_per_unit::text FROM platform_tier_prices p LEFT JOIN platform_tier_price_versions v ON v.id=p.published_version_id WHERE p.tier_id=$1`, tier).Scan(&out.VersionID, &out.Credits)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) ReadReleaseModelVersions(ctx context.Context, id string) ([]facts.ReleaseModelVersions, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT assignment_version_id::text,route_version_id::text FROM platform_tier_release_models WHERE release_id=$1 ORDER BY assignment_version_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.ReleaseModelVersions{}
	for rows.Next() {
		var m facts.ReleaseModelVersions
		if err := rows.Scan(&m.AssignmentVersionID, &m.RouteVersionID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Store) DisableRemovedCandidates(ctx context.Context, tier, id string, at time.Time) error {
	if _, err := s.tx.ExecContext(ctx, `UPDATE platform_routes SET status='disabled',revision=revision+1,updated_at=$2 WHERE tier_id=$1 AND id NOT IN(SELECT rv.route_id FROM platform_tier_release_models m JOIN platform_route_versions rv ON rv.id=m.route_version_id WHERE m.release_id=$3)`, tier, at, id); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_model_tier_assignments SET status='disabled',revision=revision+1,updated_at=$2 WHERE tier_id=$1 AND id NOT IN(SELECT av.assignment_id FROM platform_tier_release_models m JOIN platform_model_tier_assignment_versions av ON av.id=m.assignment_version_id WHERE m.release_id=$3)`, tier, at, id)
	return err
}
func (s *Store) MarkReleasePublished(ctx context.Context, id, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_tier_releases SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, id, actor, at)
	return err
}
