package billing

import (
	"time"

	"dianying.local/backend/internal/kernel"
)

// WorkspaceUsageTimeZone is the currently published business calendar.
const WorkspaceUsageTimeZone = "Asia/Shanghai"

type UsagePeriod struct {
	From, Before                   time.Time
	FromDate, BeforeDate, TimeZone string
}

// NewUsagePeriod resolves dates against the workspace calendar, independently
// of the host clock's location or the interface language.
func NewUsagePeriod(now time.Time, timeZone, fromDate, beforeDate string) (UsagePeriod, error) {
	if timeZone == "" || timeZone == "Local" {
		return UsagePeriod{}, kernel.ErrInvalid
	}
	zone, err := time.LoadLocation(timeZone)
	if err != nil {
		return UsagePeriod{}, kernel.ErrInvalid
	}
	if fromDate == "" && beforeDate == "" {
		local := now.In(zone)
		month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.UTC)
		fromDate = month.Format(time.DateOnly)
		beforeDate = month.AddDate(0, 1, 0).Format(time.DateOnly)
	}
	from, fromErr := time.ParseInLocation(time.DateOnly, fromDate, zone)
	before, beforeErr := time.ParseInLocation(time.DateOnly, beforeDate, zone)
	if fromErr != nil || beforeErr != nil || from.Year() < 1 || !before.After(from) || before.After(from.AddDate(0, 0, 366)) {
		return UsagePeriod{}, kernel.ErrInvalid
	}
	return UsagePeriod{From: from.UTC(), Before: before.UTC(), FromDate: fromDate, BeforeDate: beforeDate, TimeZone: timeZone}, nil
}

type UsageWallet struct {
	Available      string `json:"available"`
	Reserved       string `json:"reserved"`
	RefundReserved string `json:"refundReserved"`
}

type UsageSummary struct {
	Settled   string `json:"settled"`
	Returned  string `json:"returned"`
	Net       string `json:"net"`
	TaskCount int64  `json:"taskCount"`
}

type UsageEntry struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Amount           string     `json:"amount"`
	PostedAt         time.Time  `json:"postedAt"`
	OriginalEntryID  string     `json:"originalEntryId,omitempty"`
	OriginalAmount   string     `json:"originalAmount,omitempty"`
	OriginalPostedAt *time.Time `json:"originalPostedAt,omitempty"`
}

type UsagePage struct {
	WorkspaceID string       `json:"workspaceId"`
	TimeZone    string       `json:"timeZone"`
	FromDate    string       `json:"fromDate"`
	BeforeDate  string       `json:"beforeDate"`
	ReadAt      time.Time    `json:"readAt"`
	Wallet      UsageWallet  `json:"wallet"`
	Summary     UsageSummary `json:"summary"`
	Items       []UsageEntry `json:"items"`
	NextCursor  string       `json:"nextCursor,omitempty"`
}
