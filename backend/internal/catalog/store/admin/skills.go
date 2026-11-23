package catalogadminstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	identitystore "dianying.local/backend/internal/identity/store"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

type Store struct {
	tx *sql.Tx
	platformconfig.ReadStore
}

func New(tx *sql.Tx) *Store { return &Store{tx: tx, ReadStore: platformconfigstore.New(tx)} }

func (s *Store) ReadMarketingPlanTier(ctx context.Context, id string) (facts.TierPriceSnapshot, error) {
	reader := catalogreadmodel.New(s.tx)
	if err := reader.LockPublishedTier(ctx, id); err != nil {
		return facts.TierPriceSnapshot{}, err
	}
	return reader.ReadPublishedTier(ctx, id)
}

type SkillDraft = facts.SkillDraft
type SkillDisplay = facts.SkillDisplay
type SkillVersion = facts.SkillVersionRecord
type SkillSummary = facts.SkillSummary
type PageInfo = facts.PageInfo
type SkillPage = facts.SkillPage
type SkillQuery = facts.SkillQuery
type Publication = facts.Publication
type SkillDetail = facts.SkillDetail
type InputView = facts.InputView
type ConfirmationView = facts.ConfirmationView
type LocaleView = facts.LocaleView
type Readiness = facts.Readiness
type SkillPreview = facts.SkillPreview
type CapabilityOption = facts.CapabilityOption
type SkillOptions = facts.SkillOptions
type VerificationInput = facts.VerificationInput
type Verification = facts.Verification
type TemplateDependency = facts.TemplateDependency
type SkillStatusResult = facts.SkillStatusResult
type ContentLicense = facts.ContentLicense
type ContentDraft = facts.ContentDraft
type ContentVersion = facts.ContentVersion
type ContentDetail = facts.ContentDetail

const summaryColumns = `s.id::text,s.code,s.status,s.revision,s.latest_version,lv.id::text,lv.workflow,lv.display,pv.id::text,pv.version,s.updated_at`
const summaryFrom = ` FROM platform_skills s JOIN platform_skill_versions lv ON lv.skill_id=s.id AND lv.version=s.latest_version LEFT JOIN platform_skill_versions pv ON pv.id=s.published_version_id`

func scanSummary(source interface{ Scan(...any) error }) (facts.SkillSummaryRecord, error) {
	var row facts.SkillSummaryRecord
	out := &row.Summary
	var revision int64
	var workflow, publishedID sql.NullString
	var publishedVersion sql.NullInt64
	var display []byte
	if err := source.Scan(&out.ID, &out.Code, &out.Status, &revision, &out.LatestVersion, &out.LatestVersionID, &workflow, &display, &publishedID, &publishedVersion, &out.UpdatedAt); err != nil {
		return row, err
	}
	out.Revision = strconv.FormatInt(revision, 10)
	out.UpdatedAt = out.UpdatedAt.UTC()
	if workflow.Valid {
		out.Workflow = &workflow.String
	}
	var names map[string]SkillDisplay
	if err := json.Unmarshal(display, &names); err != nil {
		return row, err
	}
	row.Display = names
	if publishedID.Valid {
		v := int(publishedVersion.Int64)
		out.PublishedVersionID = &publishedID.String
		out.PublishedVersion = &v
	}
	return row, nil
}
func likePattern(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}
func (s *Store) ReadSkillSummaries(ctx context.Context, f facts.SkillListFilter) ([]facts.SkillSummaryRecord, error) {
	filters := map[string]string{"": "", "unpublished": " AND s.published_version_id IS NULL", "published": " AND pv.version=s.latest_version", "changed": " AND pv.version<s.latest_version"}
	query := "SELECT " + summaryColumns + summaryFrom + " WHERE ($2='' OR s.code ILIKE $3 OR EXISTS(SELECT 1 FROM jsonb_each(lv.display) d WHERE d.value->>'name' ILIKE $3))" + filters[f.Publication]
	args := []any{f.Limit, f.Search, likePattern(f.Search)}
	if f.CursorAt != nil {
		query += " AND (s.updated_at,s.id)<($4,$5::uuid)"
		args = append(args, *f.CursorAt, f.CursorID)
	}
	rows, err := s.tx.QueryContext(ctx, query+" ORDER BY s.updated_at DESC,s.id DESC LIMIT $1", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SkillSummaryRecord{}
	for rows.Next() {
		r, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *Store) ReadSkillSummary(ctx context.Context, id string) (facts.SkillSummaryRecord, error) {
	out, err := scanSummary(s.tx.QueryRowContext(ctx, "SELECT "+summaryColumns+summaryFrom+" WHERE s.id=$1", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}

const versionColumns = `v.id::text,v.skill_id::text,v.version,v.state,v.workflow,v.display,v.inputs,v.confirmations,v.created_by::text,v.created_at,v.published_by::text,v.published_at,
 COALESCE((SELECT jsonb_agg(c.code ORDER BY vc.position) FROM platform_skill_version_capabilities vc JOIN platform_capabilities c ON c.id=vc.capability_id WHERE vc.skill_version_id=v.id),'[]'),v.marketing_plan,v.production_profiles`

func scanVersion(row interface{ Scan(...any) error }) (SkillVersion, error) {
	var v SkillVersion
	var workflow, publishedBy sql.NullString
	var publishedAt sql.NullTime
	var display, inputs, confirmations, capabilities, plan, profiles []byte
	if err := row.Scan(&v.ID, &v.SkillID, &v.Version, &v.State, &workflow, &display, &inputs, &confirmations, &v.CreatedBy, &v.CreatedAt, &publishedBy, &publishedAt, &capabilities, &plan, &profiles); err != nil {
		return v, err
	}
	v.CreatedAt = v.CreatedAt.UTC()
	if workflow.Valid {
		v.Workflow = &workflow.String
	}
	if publishedBy.Valid {
		v.PublishedBy = &publishedBy.String
	}
	if publishedAt.Valid {
		t := publishedAt.Time.UTC()
		v.PublishedAt = &t
	}
	for _, part := range []struct {
		raw    []byte
		target any
	}{{display, &v.Display}, {inputs, &v.Inputs}, {confirmations, &v.Confirmations}, {capabilities, &v.Capabilities}} {
		if err := json.Unmarshal(part.raw, part.target); err != nil {
			return v, err
		}
	}
	if len(profiles) > 0 {
		if err := json.Unmarshal(profiles, &v.ProductionProfiles); err != nil {
			return v, err
		}
	}
	if len(plan) > 0 {
		if err := json.Unmarshal(plan, &v.MarketingPlan); err != nil {
			return v, err
		}
	}
	return v, nil
}
func (s *Store) ReadSkillVersion(ctx context.Context, skillID, versionID string) (SkillVersion, error) {
	v, err := scanVersion(s.tx.QueryRowContext(ctx, `SELECT `+versionColumns+` FROM platform_skill_versions v WHERE v.skill_id=$1 AND v.id=$2`, skillID, versionID))
	if errors.Is(err, sql.ErrNoRows) {
		return v, identity.ErrNotFound
	}
	return v, err
}
func (s *Store) LockSkill(ctx context.Context, id string) (facts.SkillState, error) {
	var st facts.SkillState
	err := s.tx.QueryRowContext(ctx, `SELECT s.code,s.status,s.revision,s.latest_version,s.published_version_id::text,(SELECT version FROM platform_skill_versions WHERE id=s.published_version_id) FROM platform_skills s WHERE s.id=$1 FOR UPDATE OF s`, id).Scan(&st.Code, &st.Status, &st.Revision, &st.Latest, &st.PublishedID, &st.PublishedVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return st, identity.ErrNotFound
	}
	return st, err
}
func (s *Store) LockDependencies(ctx context.Context, versionID string) error {
	for _, statement := range []string{
		`SELECT 1 FROM platform_capabilities WHERE id IN (SELECT capability_id FROM platform_skill_version_capabilities WHERE skill_version_id=$1) ORDER BY id FOR SHARE`,
		`SELECT 1 FROM platform_capability_tiers WHERE capability_id IN (SELECT capability_id FROM platform_skill_version_capabilities WHERE skill_version_id=$1) ORDER BY id FOR SHARE`,
		`SELECT 1 FROM platform_routes WHERE capability_id IN (SELECT capability_id FROM platform_skill_version_capabilities WHERE skill_version_id=$1) ORDER BY id FOR SHARE`,
		`SELECT 1 FROM platform_tier_prices p JOIN platform_capability_tiers t ON t.id=p.tier_id WHERE t.capability_id IN (SELECT capability_id FROM platform_skill_version_capabilities WHERE skill_version_id=$1) ORDER BY p.id FOR SHARE OF p`,
	} {
		rows, err := s.tx.QueryContext(ctx, statement, versionID)
		if err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ReadCapabilityIDs(ctx context.Context, codes []string) (map[string]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT code,id::text FROM platform_capabilities WHERE code=ANY($1::text[])`, codes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]string{}
	for rows.Next() {
		var code, id string
		if err := rows.Scan(&code, &id); err != nil {
			return nil, err
		}
		found[code] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return found, nil
}
func (s *Store) InsertSkillVersion(ctx context.Context, id, skillID string, version int, d SkillDraft, capabilities []string, actor string, now time.Time) error {
	display, _ := json.Marshal(d.Display)
	inputs, _ := json.Marshal(d.Inputs)
	confirmations, _ := json.Marshal(d.Confirmations)
	var profiles any
	if d.ProductionProfiles != nil {
		raw, err := json.Marshal(d.ProductionProfiles)
		if err != nil {
			return err
		}
		profiles = raw
	}
	var plan any
	if d.MarketingPlan != nil {
		raw, err := json.Marshal(d.MarketingPlan)
		if err != nil {
			return err
		}
		plan = raw
	}
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at,marketing_plan,production_profiles) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		id, skillID, version, d.Workflow, display, inputs, confirmations, actor, now, plan, profiles); err != nil {
		return err
	}
	for position, capability := range capabilities {
		if _, err := s.tx.ExecContext(ctx, `INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) VALUES($1,$2,$3)`, id, capability, position); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ReadPublications(ctx context.Context, id string) ([]Publication, error) {
	out := []Publication{}
	rows, err := s.tx.QueryContext(ctx, `SELECT p.id::text,p.from_version_id::text,p.from_version,p.to_version_id::text,p.to_version,p.published_by::text,p.published_at
 FROM platform_catalog_publications p WHERE p.object_kind='skill' AND p.object_id=$1 ORDER BY p.published_at DESC,p.to_version DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Publication
		var fromID sql.NullString
		var fromVersion sql.NullInt64
		if err := rows.Scan(&p.ID, &fromID, &fromVersion, &p.ToVersionID, &p.ToVersion, &p.PublishedBy, &p.PublishedAt); err != nil {
			return nil, err
		}
		p.PublishedAt = p.PublishedAt.UTC()
		if fromID.Valid {
			v := int(fromVersion.Int64)
			p.FromVersionID, p.FromVersion = &fromID.String, &v
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Finish the catalog cursor before another query uses the same transaction.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	identities := identitystore.New(s.tx)
	for i := range out {
		out[i].PublishedByEmail, err = identities.ReadAdminPublicEmail(ctx, out[i].PublishedBy)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Store) ReadCapabilityOptions(ctx context.Context) ([]CapabilityOption, error) {
	out := []CapabilityOption{}
	rows, err := s.tx.QueryContext(ctx, `SELECT c.code,c.status,v.name,c.published_version_id IS NOT NULL FROM platform_capabilities c
 LEFT JOIN platform_capability_versions v ON v.id=COALESCE(c.published_version_id,(SELECT id FROM platform_capability_versions WHERE capability_id=c.id AND version=c.latest_version)) ORDER BY c.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item CapabilityOption
		var name sql.NullString
		if err := rows.Scan(&item.Code, &item.Status, &name, &item.Published); err != nil {
			return nil, err
		}
		if name.Valid {
			item.Name = &name.String
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func (s *Store) InsertSkill(ctx context.Context, id, code, actor string, at time.Time) (bool, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO platform_skills(id,code,latest_version,created_by,created_at,updated_at) VALUES($1,$2,1,$3,$4,$4) ON CONFLICT(code) DO NOTHING`, id, code, actor, at)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
func (s *Store) AdvanceSkillDraft(ctx context.Context, id string, next int, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_skills SET latest_version=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, id, next, at)
	return err
}
func (s *Store) PublishSkillVersion(ctx context.Context, id, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_skill_versions SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, id, actor, at)
	return err
}
func (s *Store) AdvanceSkillPublication(ctx context.Context, id, version string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_skills SET published_version_id=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, id, version, at)
	return err
}
func (s *Store) AppendSkillPublication(ctx context.Context, event, id string, fromID *string, fromVersion *int, toID string, toVersion int, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_catalog_publications(id,object_kind,object_id,from_version_id,from_version,to_version_id,to_version,published_by,published_at) VALUES($1,'skill',$2,$3,$4,$5,$6,$7,$8)`, event, id, fromID, fromVersion, toID, toVersion, actor, at)
	return err
}
func (s *Store) Audit(ctx context.Context, actor, target, action string, details map[string]any) error {
	return identityinfra.AdminAudit(ctx, s.tx, actor, target, action, details)
}
func (s *Store) ReadCapabilityDependencies(ctx context.Context, id string) ([]facts.CapabilityDependency, error) {
	rows, err := s.tx.QueryContext(ctx, `WITH required AS (
  SELECT c.id,c.code,vc.position,c.status='active' AND c.published_version_id IS NOT NULL AS published
  FROM platform_skill_version_capabilities vc JOIN platform_capabilities c ON c.id=vc.capability_id WHERE vc.skill_version_id=$1
), tiers AS (
  SELECT t.id,t.capability_id,
   EXISTS(SELECT 1 FROM platform_routes r WHERE r.tier_id=t.id AND r.status='active' AND r.published_version_id IS NOT NULL) AS routed,
   EXISTS(SELECT 1 FROM platform_tier_prices p WHERE p.tier_id=t.id AND p.status='active' AND p.published_version_id IS NOT NULL) AS priced
  FROM platform_capability_tiers t WHERE t.status='active' AND t.published_version_id IS NOT NULL AND t.capability_id IN (SELECT id FROM required)
)
SELECT r.code,r.published,
 EXISTS(SELECT 1 FROM tiers t WHERE t.capability_id=r.id AND t.routed),
 EXISTS(SELECT 1 FROM tiers t WHERE t.capability_id=r.id AND t.routed AND t.priced),
 EXISTS(SELECT 1 FROM tiers t WHERE t.capability_id=r.id AND t.priced)
FROM required r ORDER BY r.position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.CapabilityDependency{}
	for rows.Next() {
		var d facts.CapabilityDependency
		if err := rows.Scan(&d.Code, &d.Published, &d.Routed, &d.RoutedTierPriced, &d.AnyTierPriced); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

var _ facts.AdminStore = (*Store)(nil)
