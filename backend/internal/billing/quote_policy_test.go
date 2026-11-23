package billing

import (
	"testing"
	"time"
)

func TestQuoteExpiryUsesProvidedInstantAcrossLocalDayBoundary(t *testing.T) {
	issued := time.Date(2026, 11, 17, 23, 55, 0, 123000000, time.FixedZone("business", 8*60*60))
	expires := QuoteExpiresAt(issued)
	if got := expires.Format(time.RFC3339Nano); got != "2026-11-17T16:10:00.123Z" {
		t.Fatalf("quote expiry changed instant or lost precision: %s", got)
	}
	if expires.Location() != time.UTC {
		t.Fatalf("quote expiry is not UTC: %v", expires.Location())
	}
}
