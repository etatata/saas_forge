package billing_test

import (
	"context"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"testing"
)

func priceLine(key, price, quantity, max string) billing.QuoteLineSpec {
	return billing.QuoteLineSpec{Key: key, CapabilityCode: "video.image_to_video", CapabilityVersionID: kernel.NewID(), CapabilitySpec: json.RawMessage(`{"durationMax":15}`), TierID: kernel.NewID(), TierVersionID: kernel.NewID(), TierSpec: json.RawMessage(`{"resolution":"720p"}`), PriceVersionID: kernel.NewID(), Unit: "second", CreditsPerUnit: price, Quantity: quantity, MaxQuantity: max, Scope: json.RawMessage(`{"stage":"production"}`)}
}
func TestQuoteCalculationRoundsEachUnitAndFreezesUpperBounds(t *testing.T) {
	input := []billing.QuoteLineSpec{priceLine("shot-b", "3", "0.5", "1.1"), priceLine("shot-a", "3", "0.5", "0.5")}
	result, err := billing.CalculateQuote(input)
	if err != nil {
		t.Fatal(err)
	}
	if result.EstimateCredits != 4 || result.MaxCredits != 6 {
		t.Fatalf("quote=%+v", result)
	}
	if result.Lines[0].Key != "shot-a" || result.Lines[1].MaxCredits != "4" {
		t.Fatalf("unstable/incorrect lines: %+v", result.Lines)
	}
	if input[0].Key != "shot-b" {
		t.Fatal("calculation mutated caller order")
	}
	input[1].TierSpec[0] = 'x'
	if !json.Valid(result.Lines[0].TierSpec) {
		t.Fatal("frozen specification aliases caller memory")
	}
}
func TestQuoteCalculationRejectsDuplicateUnitsInvalidDecimalsAndOverflow(t *testing.T) {
	base := priceLine("shot", "3", "1", "1")
	duplicate := []billing.QuoteLineSpec{base, base}
	if _, err := billing.CalculateQuote(duplicate); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("duplicate unit accepted: %v", err)
	}
	for _, value := range []string{"0", "-1", "NaN", "1/2", "1e99", " 1", "1.0000000000000000001"} {
		l := base
		l.Quantity = value
		l.MaxQuantity = value
		if _, err := billing.CalculateQuote([]billing.QuoteLineSpec{l}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("invalid quantity %q accepted: %v", value, err)
		}
	}
	l := base
	l.MaxQuantity = "0.5"
	if _, err := billing.CalculateQuote([]billing.QuoteLineSpec{l}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("inverted maximum accepted: %v", err)
	}
	l = base
	l.CreditsPerUnit = strconv.FormatInt(math.MaxInt64, 10)
	l.Quantity = "2"
	l.MaxQuantity = "2"
	if _, err := billing.CalculateQuote([]billing.QuoteLineSpec{l}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("overflow accepted: %v", err)
	}
	l = base
	l.TierSpec = json.RawMessage(`null`)
	if _, err := billing.CalculateQuote([]billing.QuoteLineSpec{l}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("missing frozen specification accepted: %v", err)
	}
}

func TestQuoteRejectsAmountOnlyPrototypeInput(t *testing.T) {
	f := fixture(t)
	if _, err := f.s.CreateQuoteWithSpec(context.Background(), f.session, f.wid, billing.QuoteSpec{ID: "unpriced", EstimateCredits: 10, MaxCredits: 20}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("amount-only quote accepted: %v", err)
	}
}

func TestQuoteRequestHashPreservesSemanticSelectionAndLargeIntegers(t *testing.T) {
	project, tier := kernel.NewID(), kernel.NewID()
	lines := []billing.QuoteLineSelection{{Key: "b", TierID: tier, Quantity: "1.0"}, {Key: "a", TierID: tier, Quantity: "2"}}
	original, err := billing.QuoteRequestHash(project, []byte(`{"revision":9007199254740993,"spec":{"aspect":"9:16"}}`), lines)
	if err != nil {
		t.Fatal(err)
	}
	reordered := []billing.QuoteLineSelection{{Key: "a", TierID: tier, Quantity: "2.00", MaxQuantity: "2"}, {Key: "b", TierID: tier, Quantity: "1", MaxQuantity: "1.000", Scope: []byte(`{}`)}}
	replay, err := billing.QuoteRequestHash(project, []byte(`{"spec":{"aspect":"9:16"},"revision":9007199254740993}`), reordered)
	if err != nil || replay != original {
		t.Fatalf("equivalent selection changed hash: %s/%s %v", original, replay, err)
	}
	changed, err := billing.QuoteRequestHash(project, []byte(`{"revision":9007199254740992,"spec":{"aspect":"9:16"}}`), lines)
	if err != nil || changed == original {
		t.Fatalf("large integer scope was rounded: %v", err)
	}
	if lines[0].Key != "b" || lines[0].Quantity != "1.0" {
		t.Fatal("request hashing mutated caller selection")
	}
}
