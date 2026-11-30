package queue

import "github.com/riverqueue/river"

type AIJobArgs struct {
	RunID string `json:"run_id"`
}

func (AIJobArgs) Kind() string { return "ai.run" }

type EmailJobArgs struct {
	MessageID string `json:"message_id"`
}

func (EmailJobArgs) Kind() string { return "notification.email" }

type PaymentReconciliationJobArgs struct {
	Provider string `json:"provider"`
}

func (PaymentReconciliationJobArgs) Kind() string { return "payment.reconcile" }

type SubscriptionReconciliationJobArgs struct {
	SubscriptionID string `json:"subscription_id"`
}

func (SubscriptionReconciliationJobArgs) Kind() string { return "subscription.reconcile" }

type R2BackupJobArgs struct {
	ObjectKey string `json:"object_key"`
}

func (R2BackupJobArgs) Kind() string { return "r2.backup" }

var _ river.JobArgs = AIJobArgs{}
var _ river.JobArgs = EmailJobArgs{}
var _ river.JobArgs = PaymentReconciliationJobArgs{}
var _ river.JobArgs = SubscriptionReconciliationJobArgs{}
var _ river.JobArgs = R2BackupJobArgs{}

type FileVerificationArgs struct{}

func (FileVerificationArgs) Kind() string { return "filevault.verify_pending" }
