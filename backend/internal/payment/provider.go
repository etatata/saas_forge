package payment

import "context"

// Provider returns an already verified payment fact for an order. Adapters
// must validate the provider signature and merchant account before returning.
// The payment domain still validates the order snapshot and transaction
// identity, so a provider cannot grant Credits by returning an unchecked
// browser redirect.
type Provider interface {
	Query(context.Context, string) (Notification, error)
}

func (s *Service) Reconcile(ctx context.Context, orderID string, provider Provider) (PaymentReceipt, error) {
	if s == nil || orderID == "" || provider == nil {
		return PaymentReceipt{}, ErrInvalid
	}
	n, err := provider.Query(ctx, orderID)
	if err != nil {
		return PaymentReceipt{}, err
	}
	if n.OrderID != orderID {
		return PaymentReceipt{}, ErrConflict
	}
	return s.ApplyNotification(n)
}
