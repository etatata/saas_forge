package billing

import (
	"errors"
	"reflect"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestMarketingSettlementVerifiesFrozenCreditBands(t *testing.T) {
	base, err := CalculateQuote([]QuoteLineSpec{budgetLine("shots", "0.11")})
	if err != nil {
		t.Fatal(err)
	}
	increase, err := PlanMarketingCoverage(base.Lines, []QuoteLineSpec{budgetLine("shots", "0.41")})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := CalculateQuote(increase.Additional)
	if err != nil {
		t.Fatal(err)
	}
	lines := []QuoteLineSnapshot{base.Lines[0], grant.Lines[0]}
	combined, bands, err := marketingSettlementBands(lines, increase.Combined[0])
	if err != nil || combined.MaxQuantity != "0.41" || combined.CoveredCredits != "" || combined.MaxCredits != "5" {
		t.Fatal(combined, err)
	}
	first, err := PlanSettlement(combined, nil, completionFact(kernel.NewID(), "0.11"))
	if err != nil || first.Charged != 2 {
		t.Fatal(first, err)
	}
	second, err := PlanSettlement(combined, []SettlementReceipt{first}, completionFact(kernel.NewID(), "0.20"))
	if err != nil || second.Charged != 2 {
		t.Fatal(second, err)
	}
	if got := postingAmounts(bands, first.Charged, first.Charged+second.Charged); !reflect.DeepEqual(got, []int64{0, 2}) {
		t.Fatal("increment should cover only the charge beyond the first band", got)
	}
	if got := postingAmounts(bands, 1, 4); !reflect.DeepEqual(got, []int64{1, 2}) {
		t.Fatal("a single completion must be able to debit both reservations", got)
	}
	if got := postingAmounts(bands, 4, 5); !reflect.DeepEqual(got, []int64{0, 1}) {
		t.Fatal("close must release only unspent capacity", got)
	}
	for _, change := range []func(*QuoteLineSnapshot){
		func(l *QuoteLineSnapshot) { l.CoveredCredits = "1" },
		func(l *QuoteLineSnapshot) { l.PriceVersionID = kernel.NewID() },
		func(l *QuoteLineSnapshot) { l.MaxCredits = "4" },
	} {
		forged := append([]QuoteLineSnapshot(nil), lines...)
		change(&forged[1])
		if _, _, err := marketingSettlementBands(forged, increase.Combined[0]); !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("mismatched grant source was accepted", err)
		}
	}
}
