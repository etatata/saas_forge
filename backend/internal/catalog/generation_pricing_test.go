package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// Break caught: real generation evidence must be usable by the same publication
// gates as video, while mismatched units and unverified output remain blocked.
func TestGenerationReleaseCostUsesVerifiedEvidenceAndCorrectUnit(t *testing.T) {
	for _, tc := range []struct{ capability, unit string }{{"script.generate", "request"}, {"image.generate", "image"}} {
		t.Run(tc.capability, func(t *testing.T) {
			m := newPricingMemory()
			m.release.Draft.CapabilityCode = tc.capability
			m.release.Draft.Unit = tc.unit
			m.evidence.Capability = tc.capability
			m.evidence.Cost = json.RawMessage(`{"currency":"CNY","unit":"` + tc.unit + `","unitCostCny":"0.2","source":"verified_rate"}`)
			cost, e := verifiedReleaseCost(context.Background(), m, m.release)
			if e != nil || cost.RatString() != "1/5" {
				t.Fatal("verified generation unavailable for release", cost, e)
			}
			m.evidence.OutputTierContains = false
			if _, e = verifiedReleaseCost(context.Background(), m, m.release); !errors.Is(e, ErrCostUnverified) {
				t.Fatal("unverified specification published", e)
			}
			m.evidence.OutputTierContains = true
			m.release.Draft.Unit = "second"
			if _, e = verifiedReleaseCost(context.Background(), m, m.release); e == nil {
				t.Fatal("wrong generation unit published")
			}
		})
	}
}
