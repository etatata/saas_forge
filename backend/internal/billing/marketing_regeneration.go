package billing

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"

	"dianying.local/backend/internal/billing/metering"
	"dianying.local/backend/internal/kernel"
)

const (
	RegenerateScriptAndStoryboard  = "script_and_storyboard"
	RegenerateKeyframe             = "keyframe"
	MarketingRegenerationQuoteKind = "marketing_preview_increment"
)

type MarketingRegeneration struct {
	WorkspaceID, BudgetID, TaskID, RootJobID string
	SourceRootJobID, SourceOutputID          string
	ActorID, ActionDigest, Kind, TargetKey   string
	FundingUnitID, ExpiryEventID             string
}

// RegenerationIncrementLine prices the one output the new authorization funds.
// A joint action produces the script and storyboard in the same request.
func (b MarketingBudget) RegenerationIncrementLine(kind string, used int64, released bool) (QuoteLineSnapshot, error) {
	err := b.RequireIncludedRegeneration(kind, used)
	if err == nil && !released {
		return QuoteLineSnapshot{}, kernel.ErrConflict
	}
	if err != nil && !errors.Is(err, ErrAdditionalQuoteRequired) {
		return QuoteLineSnapshot{}, err
	}
	if released && kind != RegenerateKeyframe {
		return QuoteLineSnapshot{}, kernel.ErrConflict
	}
	capability := "script.generate"
	if kind == RegenerateKeyframe {
		capability = "image.generate"
	}
	var line QuoteLineSpec
	for _, frozen := range b.Lines {
		if frozen.CapabilityCode == capability {
			if line.Key != "" {
				return QuoteLineSnapshot{}, kernel.ErrConflict
			}
			line = frozen.QuoteLineSpec
		}
	}
	if line.Key == "" || metering.ValidateUnit(capability, line.Unit) != nil {
		return QuoteLineSnapshot{}, kernel.ErrConflict
	}
	line.Key = "preview_regeneration_" + kind
	line.Quantity, line.MaxQuantity = "1", "1"
	line.CoveredCredits, line.TaskWaitCarry = "", nil
	quote, err := CalculateQuote([]QuoteLineSpec{line})
	if err != nil {
		return QuoteLineSnapshot{}, err
	}
	return quote.Lines[0], nil
}

func (b MarketingBudget) RequireIncludedRegeneration(kind string, used int64) error {
	if used < 0 {
		return kernel.ErrInvalid
	}
	var snapshot struct {
		Regeneration struct {
			Version string                     `json:"version"`
			Value   map[string]json.RawMessage `json:"value"`
		} `json:"marketing_regeneration"`
	}
	if err := json.Unmarshal(b.ParameterSnapshot, &snapshot); err != nil {
		return kernel.ErrConflict
	}
	parameter := snapshot.Regeneration
	version, err := strconv.ParseInt(parameter.Version, 10, 64)
	if err != nil || version < 1 {
		return kernel.ErrConflict
	}
	var keys []string
	switch kind {
	case RegenerateScriptAndStoryboard:
		keys = []string{"script", "storyboard"}
	case RegenerateKeyframe:
		keys = []string{"storyboardImage"}
	default:
		return kernel.ErrInvalid
	}
	exhausted := false
	for _, key := range keys {
		limit, ok := new(big.Rat).SetString(string(parameter.Value[key]))
		if !ok || !limit.IsInt() || !limit.Num().IsInt64() || limit.Sign() < 0 || limit.Num().Int64() > 1_000_000_000 {
			return kernel.ErrConflict
		}
		exhausted = exhausted || used >= limit.Num().Int64()
	}
	if exhausted {
		return ErrAdditionalQuoteRequired
	}
	return nil
}
