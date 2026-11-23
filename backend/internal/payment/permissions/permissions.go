// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	PaymentRead    = "payment.read"
	PaymentReissue = "payment.reissue"
	RefundApprove  = "refund.approve"
	RefundProcess  = "refund.process"
)

func All() []string { return []string{PaymentRead, PaymentReissue, RefundApprove, RefundProcess} }
