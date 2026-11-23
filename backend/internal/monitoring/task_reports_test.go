package monitoring

import (
	"testing"
	"time"
)

func TestReportCohortUsesLocalCalendarBoundaries(t *testing.T) {
	for _, test := range []struct {
		zone, from, before string
		wantFrom, wantEnd  string
	}{
		{"America/New_York", "2026-03-08", "2026-03-09", "2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z"},
		{"America/New_York", "2026-11-01", "2026-11-02", "2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z"},
		{"America/New_York", "2040-12-31", "2041-01-01", "2040-12-31T05:00:00Z", "2041-01-01T05:00:00Z"},
		{"Asia/Shanghai", "2026-03-08", "2026-03-09", "2026-03-07T16:00:00Z", "2026-03-08T16:00:00Z"},
		{"America/Sao_Paulo", "2018-11-04", "2018-11-05", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z"},
	} {
		t.Run(test.zone+"/"+test.from, func(t *testing.T) {
			filter, windows, err := (TaskReportRequest{FromDate: test.from, BeforeDate: test.before, TimeZone: test.zone}).cohort()
			if err != nil || len(windows) != 1 || filter.CreatedFrom.Format(time.RFC3339) != test.wantFrom || filter.CreatedBefore.Format(time.RFC3339) != test.wantEnd {
				t.Fatalf("unexpected UTC interval: %s – %s, %v", filter.CreatedFrom, filter.CreatedBefore, err)
			}
		})
	}
}

func TestReportCohortSplitsAnActualMidnightRollback(t *testing.T) {
	_, windows, err := (TaskReportRequest{
		FromDate: "2009-11-01", BeforeDate: "2009-11-02", TimeZone: "America/Goose_Bay",
	}).cohort()
	if err != nil || len(windows) != 2 {
		t.Fatalf("expected a disjoint date interval: %+v %v", windows, err)
	}
	for i, want := range [][2]string{
		{"2009-11-01T03:00:00Z", "2009-11-01T03:01:00Z"},
		{"2009-11-01T04:00:00Z", "2009-11-02T04:00:00Z"},
	} {
		if windows[i].From.Format(time.RFC3339) != want[0] || windows[i].Before.Format(time.RFC3339) != want[1] {
			t.Fatalf("window %d: %+v", i, windows[i])
		}
	}
}
