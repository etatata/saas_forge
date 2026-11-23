package catalog

import (
	catalogperms "dianying.local/backend/internal/catalog/permissions"

	"context"
	"dianying.local/backend/internal/catalog/facts"
	"encoding/json"
	"strconv"
	"strings"

	"dianying.local/backend/internal/identity"
)

type VerificationInput = facts.VerificationInput

type Verification = facts.Verification

type TemplateDependency = facts.TemplateDependency

type SkillStatusResult = facts.SkillStatusResult

func validEvidenceJSON(raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > 32*1024 || !json.Valid(raw) {
		return false
	}
	var object map[string]any
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func validVerificationInput(in VerificationInput) bool {
	if !validUUID(in.ObjectID) || (in.ObjectKind != "capability" && in.ObjectKind != "route" && in.ObjectKind != "tier_price" && in.ObjectKind != "skill") || !capabilityPattern.MatchString(in.Capability) || strings.TrimSpace(in.Provider) == "" || strings.TrimSpace(in.AccountRef) == "" || strings.TrimSpace(in.Region) == "" || strings.TrimSpace(in.Model) == "" || strings.TrimSpace(in.RequestID) == "" || strings.TrimSpace(in.ExternalID) == "" || (in.State != "verified" && in.State != "rejected") || strings.TrimSpace(in.EvidenceRef) == "" {
		return false
	}
	return validEvidenceJSON(in.InputSpec) && validEvidenceJSON(in.OutputSpec) && validEvidenceJSON(in.RecoverySpec) && validEvidenceJSON(in.Usage) && validEvidenceJSON(in.Cost)
}

func (s *Service) RecordVerification(ctx context.Context, session identity.Session, in VerificationInput) (Verification, error) {
	if !validVerificationInput(in) {
		return Verification{}, identity.ErrInvalid
	}
	var out Verification
	err := s.withAdmin(ctx, session, catalogperms.CatalogConfigure, func(store AdminStore, actor string) error {
		now := s.stamp()
		id := identity.NewID()
		err := store.InsertVerification(ctx, id, in, actor, now)
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, in.ObjectID, "catalog_verification_recorded", map[string]any{"objectKind": in.ObjectKind, "capabilityCode": in.Capability, "provider": in.Provider, "region": in.Region, "state": in.State, "evidenceRef": in.EvidenceRef}); err != nil {
			return err
		}
		var errRead error
		out, errRead = store.ReadVerification(ctx, id)
		return errRead
	})
	return out, err
}

func (s *Service) ListVerifications(ctx context.Context, session identity.Session, capability string) ([]Verification, error) {
	if !capabilityPattern.MatchString(capability) {
		return nil, identity.ErrInvalid
	}
	out := []Verification{}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		var err error
		out, err = store.ReadVerifications(ctx, capability)
		return err
	})
	return out, err
}

func (s *Service) SetSkillStatus(ctx context.Context, session identity.Session, id, status, reason string) (SkillStatusResult, error) {
	if !validUUID(id) || (status != "active" && status != "disabled" && status != "emergency_stopped") || strings.TrimSpace(reason) == "" || len([]rune(reason)) > 500 {
		return SkillStatusResult{}, identity.ErrInvalid
	}
	var out SkillStatusResult
	err := s.withAdmin(ctx, session, catalogperms.SkillPublish, func(store AdminStore, actor string) error {
		current, err := lockSkill(ctx, store, id)
		if err != nil {
			return err
		}
		now := s.stamp()
		if err := store.UpdateSkillStatus(ctx, id, status, now); err != nil {
			return err
		}
		deps, err := store.ReadTemplateDependencies(ctx, id)
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "catalog_skill_status_changed", map[string]any{"fromStatus": current.Status, "toStatus": status, "reason": reason, "templateDependencies": len(deps)}); err != nil {
			return err
		}
		out = SkillStatusResult{SkillID: id, Status: status, Revision: strconv.FormatInt(current.Revision+1, 10), Dependencies: deps}
		return nil
	})
	return out, err
}

func (s *Service) SkillTemplateDependencies(ctx context.Context, session identity.Session, id string) ([]TemplateDependency, error) {
	if !validUUID(id) {
		return nil, identity.ErrNotFound
	}
	out := []TemplateDependency{}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		if _, err := lockSkill(ctx, store, id); err != nil {
			return err
		}
		var err error
		out, err = store.ReadTemplateDependencies(ctx, id)
		return err
	})
	return out, err
}
