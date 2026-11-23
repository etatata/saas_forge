package catalog

import (
	"crypto/sha256"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"encoding/hex"
	"encoding/json"
)

type ProductionProfile = facts.ProductionProfile

// StaticProductProfile describes the existing static-product direction. It does
// not activate a renderer, select a provider, or alter historical skill versions.
func StaticProductProfile() ProductionProfile {
	return ProductionProfile{Key: "product-still", Name: "商品静物", Visual: "product-still-v1", Motion: "slow-push-v1", Captions: "noto-cjk-v1", Audio: "uploaded-narration-v1", Rhythm: "marketing-steady-v1", Quality: "marketing-facts-v1"}
}
func normalizeProfiles(in []ProductionProfile) ([]ProductionProfile, error) {
	if in == nil {
		return nil, nil
	} // legacy versions retain absence, not a new default
	if len(in) != 1 {
		return nil, identity.ErrInvalid
	}
	p := in[0]
	name, ok := cleanText(p.Name, maxNameRunes, false)
	expected := StaticProductProfile()
	p.Name = expected.Name
	if !ok || name == "" || p != expected {
		return nil, identity.ErrInvalid
	}
	p.Name = name
	return []ProductionProfile{p}, nil
}
func ProductionProfileDigest(p ProductionProfile) (string, error) {
	profiles, e := normalizeProfiles([]ProductionProfile{p})
	if e != nil {
		return "", e
	}
	raw, e := json.Marshal(profiles[0])
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func hasProductionProfile(d SkillDraft, key string) bool {
	for _, p := range d.ProductionProfiles {
		if p.Key == key {
			return true
		}
	}
	return false
}

// ValidateProductionProfileUse keeps current stop policy separate from the
// immutable declaration. Ordinary disable preserves already confirmed scope.
func ValidateProductionProfileUse(version facts.SkillVersion, status, key, digest string, continuing bool) error {
	if status != "active" && !(continuing && status == "disabled") {
		return identity.ErrForbidden
	}
	profiles, err := normalizeProfiles(version.ProductionProfiles)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if profile.Key != key {
			continue
		}
		actual, err := ProductionProfileDigest(profile)
		if err != nil {
			return err
		}
		if actual == digest {
			return nil
		}
	}
	return identity.ErrConflict
}
