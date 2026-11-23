package usecase

import (
	"testing"
	"time"
)

func TestSubscriptionChangesPlanAndCancels(t *testing.T) {
	subscription := Subscription{PlanKey: "starter", Status: "active"}
	if err := subscription.ChangePlan("pro", time.Now().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if subscription.PlanKey != "pro" {
		t.Fatal("plan was not changed")
	}
	if err := subscription.Cancel(); err != nil {
		t.Fatal(err)
	}
	if subscription.Status != "canceled" {
		t.Fatal("subscription was not canceled")
	}
}
