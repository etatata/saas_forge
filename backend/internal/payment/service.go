// Package payment owns payment facts and the transition rules used by the
// payment adapters. Provider-specific HTTP belongs at the application edge.
package payment

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"dianying.local/backend/internal/kernel"
)

var (
	ErrInvalid        = kernel.ErrInvalid
	ErrConflict       = kernel.ErrConflict
	ErrNotFound       = kernel.ErrNotFound
	ErrAmountMismatch = errors.New("payment amount or currency mismatch")
	ErrOrderClosed    = errors.New("payment order is closed")
)

type Currency string

const (
	CNY Currency = "CNY"
	USD Currency = "USD"
)

type PackagePrice struct {
	ID          string
	PackageCode string
	Version     int64
	Currency    Currency
	AmountMinor int64
	Credits     int64
	ValidUntil  time.Time
}

type OrderStatus string

const (
	OrderPending  OrderStatus = "pending"
	OrderPaid     OrderStatus = "paid"
	OrderClosed   OrderStatus = "closed"
	OrderCanceled OrderStatus = "canceled"
)

// Order stores the immutable price snapshot used by the provider adapter.
// Amount and currency are copied from the selected price when the order is
// created. Callers must never take either value from browser input.
type Order struct {
	ID          string       `json:"id"`
	WorkspaceID string       `json:"workspaceId"`
	AccountID   string       `json:"accountId"`
	PackageCode string       `json:"packageCode"`
	Price       PackagePrice `json:"price"`
	Status      OrderStatus  `json:"status"`
	CreatedAt   time.Time    `json:"createdAt"`
	PaidAt      *time.Time   `json:"paidAt,omitempty"`
}

type Notification struct {
	OrderID       string
	Provider      string
	ProviderTrade string
	Merchant      string
	Currency      Currency
	AmountMinor   int64
	Success       bool
}

type PaymentReceipt struct {
	OrderID       string    `json:"orderId"`
	ProviderTrade string    `json:"providerTrade"`
	Credits       int64     `json:"credits"`
	RecordedAt    time.Time `json:"recordedAt"`
}

type LatePayment struct {
	Notification
	RecordedAt time.Time `json:"recordedAt"`
}

type RefundStatus string

const (
	RefundPending    RefundStatus = "pending"
	RefundApproved   RefundStatus = "approved"
	RefundProcessing RefundStatus = "processing"
	RefundPartial    RefundStatus = "partial"
	Refunded         RefundStatus = "refunded"
	RefundRejected   RefundStatus = "rejected"
	RefundFailed     RefundStatus = "failed"
)

type Refund struct {
	ID               string       `json:"id"`
	OrderID          string       `json:"orderId"`
	AmountMinor      int64        `json:"amountMinor"`
	Status           RefundStatus `json:"status"`
	ProviderRefundID string       `json:"providerRefundId,omitempty"`
	RequestedAt      time.Time    `json:"requestedAt"`
	ApprovedAt       *time.Time   `json:"approvedAt,omitempty"`
	CompletedAt      *time.Time   `json:"completedAt,omitempty"`
}

// Service is a small transactional core for provider adapters. The
// production store can implement the same transitions against SQL. Keeping
// the invariants here makes callbacks and active queries behave identically.
type Service struct {
	mu       sync.Mutex
	merchant string
	orders   map[string]Order
	receipts map[string]PaymentReceipt
	trades   map[string]string
	late     map[string]LatePayment
	refunds  map[string]Refund
	now      func() time.Time
}

func New(merchant string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{merchant: strings.TrimSpace(merchant), orders: map[string]Order{}, receipts: map[string]PaymentReceipt{}, trades: map[string]string{}, late: map[string]LatePayment{}, refunds: map[string]Refund{}, now: now}
}

func (s *Service) CreateOrder(workspaceID, accountID, id string, price PackagePrice) (Order, error) {
	if s == nil || s.merchant == "" || workspaceID == "" || accountID == "" || id == "" || price.PackageCode == "" || price.Version <= 0 || price.AmountMinor <= 0 || price.Credits <= 0 || (price.Currency != CNY && price.Currency != USD) || price.ValidUntil.IsZero() {
		return Order{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orders[id]; ok {
		return Order{}, ErrConflict
	}
	now := s.now().UTC()
	order := Order{ID: id, WorkspaceID: workspaceID, AccountID: accountID, PackageCode: price.PackageCode, Price: price, Status: OrderPending, CreatedAt: now}
	s.orders[id] = order
	return order, nil
}

func (s *Service) ApplyNotification(in Notification) (PaymentReceipt, error) {
	if s == nil || in.OrderID == "" || in.Provider == "" || in.ProviderTrade == "" || in.Merchant == "" || in.Currency == "" || in.AmountMinor <= 0 {
		return PaymentReceipt{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[in.OrderID]
	if !ok {
		return PaymentReceipt{}, ErrNotFound
	}
	if in.Provider != "sandbox" && in.Provider != "selected" {
		return PaymentReceipt{}, ErrInvalid
	}
	if in.Merchant != s.merchant || in.Currency != order.Price.Currency || in.AmountMinor != order.Price.AmountMinor {
		return PaymentReceipt{}, ErrAmountMismatch
	}
	if prior, ok := s.trades[in.ProviderTrade]; ok && prior != order.ID {
		return PaymentReceipt{}, ErrConflict
	}
	if receipt, ok := s.receipts[order.ID]; ok {
		if receipt.ProviderTrade != in.ProviderTrade {
			return PaymentReceipt{}, ErrConflict
		}
		return receipt, nil
	}
	if !in.Success {
		return PaymentReceipt{}, ErrConflict
	}
	if order.Status == OrderCanceled || order.Status == OrderClosed {
		s.late[in.ProviderTrade] = LatePayment{Notification: in, RecordedAt: s.now().UTC()}
		return PaymentReceipt{}, ErrOrderClosed
	}
	now := s.now().UTC()
	receipt := PaymentReceipt{OrderID: order.ID, ProviderTrade: in.ProviderTrade, Credits: order.Price.Credits, RecordedAt: now}
	order.Status = OrderPaid
	order.PaidAt = &now
	s.orders[order.ID] = order
	s.receipts[order.ID] = receipt
	s.trades[in.ProviderTrade] = order.ID
	return receipt, nil
}

func (s *Service) LatePayments() []LatePayment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LatePayment, 0, len(s.late))
	for _, p := range s.late {
		out = append(out, p)
	}
	return out
}

func (s *Service) RequestRefund(id, orderID string, amountMinor int64) (Refund, error) {
	if s == nil || id == "" || orderID == "" || amountMinor <= 0 {
		return Refund{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.refunds[id]; ok {
		return Refund{}, ErrConflict
	}
	order, ok := s.orders[orderID]
	if !ok {
		return Refund{}, ErrNotFound
	}
	if order.Status != OrderPaid {
		return Refund{}, ErrConflict
	}
	refunded := int64(0)
	for _, r := range s.refunds {
		if r.OrderID == orderID && (r.Status == RefundApproved || r.Status == RefundProcessing || r.Status == RefundPartial || r.Status == Refunded) {
			refunded += r.AmountMinor
		}
	}
	if amountMinor > order.Price.AmountMinor-refunded {
		return Refund{}, ErrConflict
	}
	r := Refund{ID: id, OrderID: orderID, AmountMinor: amountMinor, Status: RefundPending, RequestedAt: s.now().UTC()}
	s.refunds[id] = r
	return r, nil
}

func (s *Service) ApproveRefund(id string, approved bool) (Refund, error) {
	if s == nil || id == "" {
		return Refund{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refunds[id]
	if !ok {
		return Refund{}, ErrNotFound
	}
	if r.Status != RefundPending {
		return r, nil
	}
	if !approved {
		r.Status = RefundRejected
	} else {
		now := s.now().UTC()
		r.Status = RefundApproved
		r.ApprovedAt = &now
	}
	s.refunds[id] = r
	return r, nil
}

func (s *Service) RecordRefundResult(id, providerRefundID string, refundedMinor int64, success bool) (Refund, error) {
	if s == nil || id == "" || providerRefundID == "" || refundedMinor <= 0 {
		return Refund{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refunds[id]
	if !ok {
		return Refund{}, ErrNotFound
	}
	if r.Status == Refunded || r.Status == RefundPartial || r.Status == RefundFailed {
		return r, nil
	}
	if r.Status != RefundApproved && r.Status != RefundProcessing {
		return Refund{}, ErrConflict
	}
	if refundedMinor > r.AmountMinor {
		return Refund{}, ErrConflict
	}
	r.ProviderRefundID = providerRefundID
	now := s.now().UTC()
	r.CompletedAt = &now
	if !success {
		r.Status = RefundFailed
	} else if refundedMinor < r.AmountMinor {
		r.Status = RefundPartial
	} else {
		r.Status = Refunded
	}
	s.refunds[id] = r
	return r, nil
}

func (s *Service) CloseOrder(id string) error {
	if s == nil || id == "" {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[id]
	if !ok {
		return ErrNotFound
	}
	if order.Status == OrderPaid {
		return ErrConflict
	}
	if order.Status == OrderClosed {
		return nil
	}
	order.Status = OrderClosed
	s.orders[id] = order
	return nil
}

func (s *Service) Order(id string) (Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	return o, ok
}

// Orders returns a stable read-only snapshot for one workspace. Admin callers
// still apply their own permission check before exposing these facts.
func (s *Service) Orders(workspaceID string) []Order {
	if s == nil || workspaceID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Order, 0)
	for _, order := range s.orders {
		if order.WorkspaceID == workspaceID {
			out = append(out, order)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// Receipt returns the durable delivery fact for an order. A caller can use
// this for an authorized idempotent reissue after payment succeeded but the
// original Credits delivery response was lost.
func (s *Service) Receipt(id string) (PaymentReceipt, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.receipts[id]
	return r, ok
}

func (s *Service) Reissue(id string) (PaymentReceipt, error) {
	if s == nil || id == "" {
		return PaymentReceipt{}, ErrInvalid
	}
	r, ok := s.Receipt(id)
	if !ok {
		return PaymentReceipt{}, ErrConflict
	}
	return r, nil
}

func (s *Service) Refund(id string) (Refund, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refunds[id]
	return r, ok
}
