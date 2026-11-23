package billing

import (
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

func TestMerchantUsagePeriodUsesBusinessCalendar(t *testing.T) {
	clock := time.Date(2026, 10, 31, 16, 15, 0, 0, time.UTC)
	month, err := NewUsagePeriod(clock, "Asia/Shanghai", "", "")
	if err != nil || month.FromDate != "2026-11-01" || month.BeforeDate != "2026-12-01" || month.From.Format(time.RFC3339) != "2026-10-31T16:00:00Z" || month.Before.Format(time.RFC3339) != "2026-11-30T16:00:00Z" {
		t.Fatalf("Shanghai month: %+v, %v", month, err)
	}
	day, err := NewUsagePeriod(clock, "America/New_York", "2026-03-08", "2026-03-09")
	if err != nil || day.Before.Sub(day.From) != 23*time.Hour {
		t.Fatalf("local spring-forward date: %+v, %v", day, err)
	}
}

func TestMerchantUsagePeriodRejectsIncompleteAndInvalidDates(t *testing.T) {
	for _, dates := range [][2]string{
		{"2026-11-01", ""},
		{"2026-02-30", "2026-03-02"},
		{"2026-11-02", "2026-11-01"},
		{"2024-01-01", "2026-11-01"},
		{"0000-01-01", "0000-02-01"},
	} {
		if _, err := NewUsagePeriod(time.Now(), "Asia/Shanghai", dates[0], dates[1]); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("dates %q: %v", dates, err)
		}
	}
}
