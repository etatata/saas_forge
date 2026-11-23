package subscription

import "time"

type Status string

const (
	Active    Status = "active"
	Canceled  Status = "canceled"
	PastDue   Status = "past_due"
	Completed Status = "completed"
)

type Subscription struct {
	ID               string
	WorkspaceID      string
	PlanKey          string
	Status           Status
	CurrentPeriodEnd time.Time
}

func ApplyWebhook(current Subscription, status Status, periodEnd time.Time) Subscription {
	current.Status = status
	if !periodEnd.IsZero() {
		current.CurrentPeriodEnd = periodEnd
	}
	return current
}
