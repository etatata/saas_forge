package usecase

import (
	"errors"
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

type Service struct {
	mu        sync.Mutex
	processed map[string]Webhook
}

func NewService() *Service { return &Service{processed: map[string]Webhook{}} }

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
	PlanKey, Status string
	PeriodEnd       time.Time
}

func ApplyEvent(current Subscription, status string, periodEnd time.Time) Subscription {
	current.Status = status
	if !periodEnd.IsZero() {
		current.PeriodEnd = periodEnd
	}
	return current
}
