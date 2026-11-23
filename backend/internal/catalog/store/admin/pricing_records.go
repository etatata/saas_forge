package catalogadminstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type catalogRecord struct{ table, versions, owner, kind string }

var (
	capabilityRecord = catalogRecord{"platform_capabilities", "platform_capability_versions", "capability_id", "capability"}
	tierRecord       = catalogRecord{"platform_capability_tiers", "platform_capability_tier_versions", "tier_id", "capability_tier"}
	assignmentRecord = catalogRecord{"platform_model_tier_assignments", "platform_model_tier_assignment_versions", "assignment_id", "model_tier_assignment"}
	routeRecord      = catalogRecord{"platform_routes", "platform_route_versions", "route_id", "route"}
	priceRecord      = catalogRecord{"platform_tier_prices", "platform_tier_price_versions", "price_id", "tier_price"}
)

// keys and fields are built only by typed persistence methods in this package.
// Neither table names nor column names are accepted from an HTTP request.
func saveCatalogRecord(ctx context.Context, tx *sql.Tx, o catalogRecord, keys, fields map[string]any, actor string, now time.Time) (id, versionID string, revision int64, err error) {
	cols := make([]string, 0, len(keys))
	for k := range keys {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	args := []any{}
	where := []string{}
	for _, k := range cols {
		args = append(args, keys[k])
		where = append(where, fmt.Sprintf("%s=$%d", k, len(args)))
	}
	var latest int
	err = tx.QueryRowContext(ctx, `SELECT id::text,latest_version,revision FROM `+o.table+` WHERE `+strings.Join(where, " AND ")+` FOR UPDATE`, args...).Scan(&id, &latest, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		id = identity.NewID()
		insertCols := append(append([]string{}, cols...), "id", "created_by", "created_at", "updated_at")
		insertArgs := append(append([]any{}, args...), id, actor, now, now)
		ph := []string{}
		for i := range insertArgs {
			ph = append(ph, fmt.Sprintf("$%d", i+1))
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO `+o.table+` (`+strings.Join(insertCols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, insertArgs...); err != nil {
			return
		}
		revision = 1
		latest = 0
	} else if err != nil {
		return
	}
	versionID = identity.NewID()
	version := latest + 1
	fieldCols := make([]string, 0, len(fields))
	for k := range fields {
		fieldCols = append(fieldCols, k)
	}
	sort.Strings(fieldCols)
	insertCols := []string{"id", o.owner, "version", "created_by", "created_at"}
	insertArgs := []any{versionID, id, version, actor, now}
	for _, k := range fieldCols {
		insertCols = append(insertCols, k)
		insertArgs = append(insertArgs, fields[k])
	}
	ph := []string{}
	for i := range insertArgs {
		ph = append(ph, fmt.Sprintf("$%d", i+1))
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO `+o.versions+` (`+strings.Join(insertCols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, insertArgs...); err != nil {
		return
	}
	_, err = tx.ExecContext(ctx, `UPDATE `+o.table+` SET latest_version=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, id, version, now)
	revision++
	return
}

func pricingRecord(kind facts.PriceRecordKind) (catalogRecord, error) {
	switch kind {
	case facts.CapabilityRecord:
		return capabilityRecord, nil
	case facts.TierRecord:
		return tierRecord, nil
	case facts.AssignmentRecord:
		return assignmentRecord, nil
	case facts.RouteRecord:
		return routeRecord, nil
	case facts.PriceRecord:
		return priceRecord, nil
	}
	return catalogRecord{}, identity.ErrInvalid
}
func (s *Store) ReadPricingVersion(ctx context.Context, kind facts.PriceRecordKind, versionID string) (facts.PricingVersionHead, error) {
	var out facts.PricingVersionHead
	o, err := pricingRecord(kind)
	if err != nil {
		return out, err
	}
	err = s.tx.QueryRowContext(ctx, `SELECT s.id::text,v.version,v.state,s.latest_version,s.published_version_id::text,old.version FROM `+o.versions+` v JOIN `+o.table+` s ON s.id=v.`+o.owner+` LEFT JOIN `+o.versions+` old ON old.id=s.published_version_id WHERE v.id=$1`, versionID).Scan(&out.ObjectID, &out.Version, &out.State, &out.Latest, &out.PreviousID, &out.PreviousVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) PublishPricingVersion(ctx context.Context, kind facts.PriceRecordKind, versionID string, head facts.PricingVersionHead, actor string, at time.Time) error {
	o, err := pricingRecord(kind)
	if err != nil {
		return err
	}
	if _, err = s.tx.ExecContext(ctx, `UPDATE `+o.versions+` SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, versionID, actor, at); err != nil {
		return err
	}
	if _, err = s.tx.ExecContext(ctx, `UPDATE `+o.table+` SET published_version_id=$2,status='active',revision=revision+1,updated_at=$3 WHERE id=$1`, head.ObjectID, versionID, at); err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO platform_catalog_publications(id,object_kind,object_id,from_version_id,from_version,to_version_id,to_version,published_by,published_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, identity.NewID(), o.kind, head.ObjectID, head.PreviousID, head.PreviousVersion, versionID, head.Version, actor, at)
	return err
}
func (s *Store) appendRecord(ctx context.Context, o catalogRecord, keys, fields map[string]any, actor string, at time.Time) (facts.VersionRef, error) {
	id, v, rev, err := saveCatalogRecord(ctx, s.tx, o, keys, fields, actor, at)
	return facts.VersionRef{ID: id, VersionID: v, Revision: rev}, err
}
func (s *Store) FindSharedCapability(ctx context.Context, code, name string, spec json.RawMessage) (facts.VersionRef, bool, error) {
	var out facts.VersionRef
	err := s.tx.QueryRowContext(ctx, `SELECT c.id::text,v.id::text,c.revision FROM platform_capabilities c JOIN platform_capability_versions v ON v.capability_id=c.id WHERE c.code=$1 AND v.name=$2 AND v.spec=$3::jsonb AND (v.id=c.published_version_id OR (v.version=c.latest_version AND v.state='draft')) ORDER BY (v.id=c.published_version_id) DESC NULLS LAST,v.version DESC LIMIT 1 FOR UPDATE OF c`, code, name, spec).Scan(&out.ID, &out.VersionID, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) AppendCapabilityDraft(ctx context.Context, code, name string, spec json.RawMessage, actor string, at time.Time) (facts.VersionRef, error) {
	return s.appendRecord(ctx, capabilityRecord, map[string]any{"code": code}, map[string]any{"name": name, "spec": spec}, actor, at)
}
func (s *Store) AppendTierDraft(ctx context.Context, cap, code, name string, spec json.RawMessage, actor string, at time.Time) (facts.VersionRef, error) {
	return s.appendRecord(ctx, tierRecord, map[string]any{"capability_id": cap, "code": code}, map[string]any{"name": name, "spec": spec}, actor, at)
}
func (s *Store) AppendTierPriceDraft(ctx context.Context, tier, credits, unit, actor string, at time.Time) (facts.VersionRef, error) {
	return s.appendRecord(ctx, priceRecord, map[string]any{"tier_id": tier}, map[string]any{"credits_per_unit": credits, "unit": unit}, actor, at)
}
func (s *Store) AppendAssignmentDraft(ctx context.Context, tier string, m TierModelDraft, actor string, at time.Time) (facts.VersionRef, error) {
	return s.appendRecord(ctx, assignmentRecord, map[string]any{"tier_id": tier, "provider": m.Provider, "model": m.Model}, map[string]any{"priority": m.Priority, "params": json.RawMessage(`{}`)}, actor, at)
}
func (s *Store) AppendRouteDraft(ctx context.Context, cap, tier, assignment, code string, m TierModelDraft, actor string, at time.Time) (facts.VersionRef, error) {
	return s.appendRecord(ctx, routeRecord, map[string]any{"capability_id": cap, "tier_id": tier, "code": code}, map[string]any{"tier_id": tier, "assignment_id": assignment, "account_ref": m.AccountRef, "region": m.Region}, actor, at)
}
