// Package catalogtest presets published catalog objects for tests and local replays.
// It writes rows directly and deliberately skips the publication flows that tasks 5.3
// and 5.6 own (verification records, margin checks, atomic route/price publication).
// It must never be wired into a runtime command or HTTP handler.
package catalogtest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
)

// Chain describes the objects behind one capability. Missing objects are created;
// existing ones (matched by code) are reused, so a later call can complete a chain.
type Chain struct {
	RouteCode                string
	Model                    string
	CapabilitySpec, TierSpec json.RawMessage
	Unit                     string
	Capability               string
	CapabilityPublished      bool
	Route                    bool
	Price                    bool
}

type ChainIDs struct {
	CapabilityID, CapabilityVersionID string
	TierID, TierVersionID             string
	AssignmentID, AssignmentVersionID string
	RouteID, RouteVersionID           string
	PriceID, PriceVersionID           string
}

type object struct {
	stable, versions, owner string
}

var (
	capabilities = object{"platform_capabilities", "platform_capability_versions", "capability_id"}
	tiers        = object{"platform_capability_tiers", "platform_capability_tier_versions", "tier_id"}
	assignments  = object{"platform_model_tier_assignments", "platform_model_tier_assignment_versions", "assignment_id"}
	routes       = object{"platform_routes", "platform_route_versions", "route_id"}
	prices       = object{"platform_tier_prices", "platform_tier_price_versions", "price_id"}
	skills       = object{"platform_skills", "platform_skill_versions", "skill_id"}
	templates    = object{"platform_templates", "platform_template_versions", "template_id"}
)

// Admin inserts a disabled admin row to own fixture objects; it cannot log in.
func Admin(ctx context.Context, db *sql.DB, email string) (string, error) {
	id := identity.NewID()
	err := identitystore.New(db).InsertAdmin(ctx, identity.AdminProvisionRecord{ID: id, Email: email, PasswordHash: "!fixture", Status: "disabled", Permissions: []string{}, CreatedAt: time.Now().UTC()})
	return id, err
}

// Publish creates or completes the chain for one capability code.
func Publish(ctx context.Context, db *sql.DB, actor string, c Chain) (ChainIDs, error) {
	var ids ChainIDs
	err := database.WithinTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		f := fixture{ctx, tx, actor}
		if ids.CapabilityID, err = f.identity(capabilities, map[string]any{"code": c.Capability}); err != nil {
			return err
		}
		name := c.Capability
		if ids.CapabilityVersionID, err = f.version(capabilities, ids.CapabilityID, chainSpec(name, c.CapabilitySpec), c.CapabilityPublished); err != nil {
			return err
		}
		if !c.Route && !c.Price {
			return nil
		}
		if ids.TierID, err = f.identity(tiers, map[string]any{"capability_id": ids.CapabilityID, "code": "standard"}); err != nil {
			return err
		}
		if ids.TierVersionID, err = f.version(tiers, ids.TierID, chainSpec("标准档", c.TierSpec), true); err != nil {
			return err
		}
		if c.Route {
			model := c.Model
			if model == "" {
				model = "wan2.7"
			}
			if ids.AssignmentID, err = f.identity(assignments, map[string]any{"tier_id": ids.TierID, "provider": "bailian", "model": model}); err != nil {
				return err
			}
			if ids.AssignmentVersionID, err = f.version(assignments, ids.AssignmentID, map[string]any{"priority": 0}, true); err != nil {
				return err
			}
			routeCode := c.RouteCode
			if routeCode == "" {
				routeCode = "primary"
			}
			if ids.RouteID, err = f.identity(routes, map[string]any{"capability_id": ids.CapabilityID, "tier_id": ids.TierID, "code": routeCode}); err != nil {
				return err
			}
			if ids.RouteVersionID, err = f.version(routes, ids.RouteID, map[string]any{"tier_id": ids.TierID, "assignment_id": ids.AssignmentID, "account_ref": "bailian-m1-cn-beijing", "region": "cn-beijing"}, true); err != nil {
				return err
			}
		}
		if c.Price {
			if ids.PriceID, err = f.identity(prices, map[string]any{"tier_id": ids.TierID}); err != nil {
				return err
			}
			unit := c.Unit
			if unit == "" {
				unit = "second"
			}
			if ids.PriceVersionID, err = f.version(prices, ids.PriceID, map[string]any{"credits_per_unit": 10, "unit": unit}, true); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}

type SkillIDs struct{ SkillID, VersionID string }

// PublishSkill writes a complete zh-CN marketing skill version and publishes it
// without the console checks, for tests of merchant read paths.
func PublishSkill(ctx context.Context, db *sql.DB, actor, code, name string) (SkillIDs, error) {
	return writeSkill(ctx, db, actor, code, name, true)
}

// DraftSkill writes a skill whose only version is a draft.
func DraftSkill(ctx context.Context, db *sql.DB, actor, code, name string) (SkillIDs, error) {
	return writeSkill(ctx, db, actor, code, name, false)
}

func writeSkill(ctx context.Context, db *sql.DB, actor, code, name string, publish bool) (SkillIDs, error) {
	var ids SkillIDs
	err := database.WithinTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		f := fixture{ctx, tx, actor}
		if ids.SkillID, err = f.identity(skills, map[string]any{"code": code}); err != nil {
			return err
		}
		ids.VersionID, err = f.version(skills, ids.SkillID, map[string]any{
			"workflow":      "marketing_video",
			"display":       fmt.Sprintf(`{"zh-CN":{"name":%q,"description":"测试技能"}}`, name),
			"inputs":        `[{"key":"prompt","kind":"text","required":true,"labels":{"zh-CN":"创作提示词"}}]`,
			"confirmations": `[{"key":"script","labels":{"zh-CN":"确认脚本"}}]`,
		}, publish)
		return err
	})
	return ids, err
}

type TemplateIDs struct{ TemplateID, VersionID string }

// PublishTemplate binds a published template version to an exact skill version.
func PublishTemplate(ctx context.Context, db *sql.DB, actor, code, skillID, skillVersionID string) (TemplateIDs, error) {
	return PublishTemplateWithCategory(ctx, db, actor, code, skillID, skillVersionID, "template", nil, nil)
}

func PublishTemplateWithCategory(ctx context.Context, db *sql.DB, actor, code, skillID, skillVersionID, category string, hotFrom, hotUntil *time.Time) (TemplateIDs, error) {
	var ids TemplateIDs
	err := database.WithinTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		f := fixture{ctx, tx, actor}
		if ids.TemplateID, err = f.identity(templates, map[string]any{"code": code}); err != nil {
			return err
		}
		values := map[string]any{"title": `{"zh-CN":"测试模板"}`, "skill_id": skillID, "skill_version_id": skillVersionID, "category": category}
		if hotFrom != nil {
			values["hot_from"] = *hotFrom
		}
		if hotUntil != nil {
			values["hot_until"] = *hotUntil
		}
		ids.VersionID, err = f.version(templates, ids.TemplateID, values, true)
		return err
	})
	return ids, err
}

type fixture struct {
	ctx   context.Context
	tx    *sql.Tx
	actor string
}

// identity finds the stable row matching keys or inserts it.
func (f fixture) identity(o object, keys map[string]any) (string, error) {
	cols, args, where := []string{}, []any{}, []string{}
	for col, value := range keys {
		cols = append(cols, col)
		args = append(args, value)
		where = append(where, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	var id string
	err := f.tx.QueryRowContext(f.ctx, "SELECT id::text FROM "+o.stable+" WHERE "+strings.Join(where, " AND "), args...).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = identity.NewID()
	cols = append(cols, "id", "created_by", "created_at", "updated_at")
	args = append(args, id, f.actor)
	placeholders := make([]string, 0, len(cols))
	for i := range len(args) {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
	}
	placeholders = append(placeholders, "now()", "now()")
	_, err = f.tx.ExecContext(f.ctx, "INSERT INTO "+o.stable+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(placeholders, ",")+")", args...)
	return id, err
}

// version returns the current published version, or the latest draft when publish is
// false; otherwise it appends a version and optionally publishes it.
func (f fixture) version(o object, owner string, values map[string]any, publish bool) (string, error) {
	var published, latest sql.NullString
	if err := f.tx.QueryRowContext(f.ctx, "SELECT published_version_id::text,(SELECT id::text FROM "+o.versions+" WHERE "+o.owner+"=s.id AND version=s.latest_version) FROM "+o.stable+" s WHERE id=$1", owner).Scan(&published, &latest); err != nil {
		return "", err
	}
	if published.Valid {
		return published.String, nil
	}
	id := latest.String
	if !latest.Valid {
		id = identity.NewID()
		cols, args := []string{"id", o.owner, "version", "created_by", "created_at"}, []any{id, owner, 1, f.actor}
		placeholders := []string{"$1", "$2", "$3", "$4", "now()"}
		for col, value := range values {
			cols = append(cols, col)
			args = append(args, value)
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		}
		if _, err := f.tx.ExecContext(f.ctx, "INSERT INTO "+o.versions+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(placeholders, ",")+")", args...); err != nil {
			return "", err
		}
		if _, err := f.tx.ExecContext(f.ctx, "UPDATE "+o.stable+" SET latest_version=1,revision=revision+1,updated_at=now() WHERE id=$1", owner); err != nil {
			return "", err
		}
		if o == skills {
			if _, err := f.tx.ExecContext(f.ctx, "INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) SELECT $1,id,0 FROM platform_capabilities WHERE code='video.image_to_video'", id); err != nil {
				return "", err
			}
		}
	}
	if !publish {
		return id, nil
	}
	if _, err := f.tx.ExecContext(f.ctx, "UPDATE "+o.versions+" SET state='published',published_by=$2,published_at=now() WHERE id=$1", id, f.actor); err != nil {
		return "", err
	}
	if _, err := f.tx.ExecContext(f.ctx, "UPDATE "+o.stable+" SET published_version_id=$2,revision=revision+1,updated_at=now() WHERE id=$1", owner, id); err != nil {
		return "", err
	}
	kind := map[object]string{capabilities: "capability", tiers: "capability_tier", assignments: "model_tier_assignment", routes: "route", prices: "tier_price", skills: "skill", templates: "template"}[o]
	_, err := f.tx.ExecContext(f.ctx, "INSERT INTO platform_catalog_publications(id,object_kind,object_id,to_version_id,to_version,published_by,published_at) SELECT $1,$2,$3,id,version,$4,now() FROM "+o.versions+" WHERE id=$5", identity.NewID(), kind, owner, f.actor, id)
	return id, err
}

func chainSpec(name string, spec json.RawMessage) map[string]any {
	values := map[string]any{"name": name}
	if len(spec) > 0 {
		values["spec"] = string(spec)
	}
	return values
}
