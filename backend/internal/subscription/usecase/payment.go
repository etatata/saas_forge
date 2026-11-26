package usecase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var ErrWebhookAlreadyProcessed = errors.New("webhook already processed")

type Webhook struct {
	Provider, EventID, Type string
	Payload                 []byte
}
type Gateway interface {
	CreateCheckoutURL(planKey, successURL, cancelURL string) (string, error)
}

type CheckoutRequest struct {
	PlanKey, Currency string
	AmountMinor       int64
	IdempotencyKey    string
}

func ValidateCheckout(request CheckoutRequest) error {
	if request.PlanKey == "" || request.Currency == "" || request.AmountMinor <= 0 || request.IdempotencyKey == "" {
		return errors.New("invalid checkout request")
	}
	return nil
}

type StripeGateway struct{ CheckoutEndpoint string }

func (g StripeGateway) CreateCheckoutURL(planKey, successURL, cancelURL string) (string, error) {
	if planKey == "" || successURL == "" || cancelURL == "" {
		return "", errors.New("checkout parameters are required")
	}
	endpoint := g.CheckoutEndpoint
	if endpoint == "" {
		endpoint = "https://checkout.stripe.com"
	}
	return fmt.Sprintf("%s/pay?plan=%s&success_url=%s&cancel_url=%s", endpoint, planKey, successURL, cancelURL), nil
}

type Service struct {
	mu            sync.Mutex
	processed     map[string]Webhook
	subscriptions map[string]Subscription
}

type ReconciliationResult struct {
	Previous, Current string
	Changed           bool
	Reason            string
}

type SubscriptionProvider interface {
	FetchSubscription(context.Context, string) (string, error)
}

func ReconcileFromProvider(ctx context.Context, current Subscription, subscriptionID string, provider SubscriptionProvider) (Subscription, ReconciliationResult, error) {
	if provider == nil || subscriptionID == "" {
		return current, ReconciliationResult{}, errors.New("reconciliation provider and subscription ID are required")
	}
	remoteStatus, err := provider.FetchSubscription(ctx, subscriptionID)
	if err != nil {
		return current, ReconciliationResult{}, err
	}
	return ReconcileSubscription(current, remoteStatus)
}

func ReconcileSubscription(current Subscription, remoteStatus string) (Subscription, ReconciliationResult, error) {
	if !validSubscriptionStatus(remoteStatus) {
		return current, ReconciliationResult{}, errors.New("remote subscription status is required")
	}
	if current.Status == "canceled" && remoteStatus != "canceled" {
		return current, ReconciliationResult{}, errors.New("canceled subscription cannot regress")
	}
	result := ReconciliationResult{Previous: current.Status, Current: remoteStatus, Reason: "provider_sync"}
	if current.Status != remoteStatus {
		current.Status, result.Changed = remoteStatus, true
	}
	return current, result, nil
}

func validSubscriptionStatus(status string) bool {
	switch status {
	case "trialing", "active", "past_due", "canceled", "unpaid", "incomplete", "incomplete_expired":
		return true
	default:
		return false
	}
}

func NewService() *Service {
	return &Service{processed: map[string]Webhook{}, subscriptions: map[string]Subscription{}}
}

type Plan struct {
	Key       string
	Kind      string
	TrialDays int
}

func (s *Service) StartSubscription(workspaceID string, plan Plan, idempotencyKey string) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if workspaceID == "" || plan.Key == "" || idempotencyKey == "" {
		return Subscription{}, errors.New("subscription parameters are required")
	}
	if existing, ok := s.subscriptions[idempotencyKey]; ok {
		return existing, nil
	}
	status := "active"
	if plan.TrialDays > 0 {
		status = "trialing"
	}
	subscription := Subscription{WorkspaceID: workspaceID, PlanKey: plan.Key, Status: status}
	s.subscriptions[idempotencyKey] = subscription
	return subscription, nil
}

func (s *Service) HandleWebhook(event Webhook) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := event.Provider + ":" + event.EventID
	if _, ok := s.processed[key]; ok {
		return ErrWebhookAlreadyProcessed
	}
	s.processed[key] = event
	return nil
}

type Subscription struct {
	ID                     string
	WorkspaceID            string
	PlanKey, Status        string
	Provider               string
	ProviderSubscriptionID string
	PeriodEnd              time.Time
}

type Invoice struct {
	ID, OrderID, Currency string
	AmountMinor           int64
	Status                string
}

func (s *Subscription) ChangePlan(planKey string, periodEnd time.Time) error {
	if s.Status != "active" && s.Status != "trialing" {
		return errors.New("subscription is not active")
	}
	if planKey == "" {
		return errors.New("plan key is required")
	}
	s.PlanKey, s.PeriodEnd = planKey, periodEnd
	return nil
}

func (s *Subscription) Cancel() error {
	if s.Status == "canceled" {
		return errors.New("subscription is already canceled")
	}
	s.Status = "canceled"
	return nil
}

type Order struct {
	ID, PlanKey, Provider string
	Status                string
	AmountMinor           int64
}

func (o *Order) Complete(providerOrderID string) error {
	if o.Status != "pending" || providerOrderID == "" {
		return errors.New("order cannot be completed")
	}
	o.Status = "completed"
	o.Provider = providerOrderID
	return nil
}

func (o *Order) Refund() error {
	if o.Status != "completed" {
		return errors.New("only completed orders can be refunded")
	}
	o.Status = "refunded"
	return nil
}

func ApplyEvent(current Subscription, status string, periodEnd time.Time) Subscription {
	current.Status = status
	if !periodEnd.IsZero() {
		current.PeriodEnd = periodEnd
	}
	return current
}
