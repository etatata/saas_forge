package queue

import "testing"

func TestRiverJobKindsAreStable(t *testing.T) {
	tests := []struct{ kind, got string }{
		{"ai.run", (AIJobArgs{}).Kind()},
		{"notification.email", (EmailJobArgs{}).Kind()},
		{"payment.reconcile", (PaymentReconciliationJobArgs{}).Kind()},
		{"subscription.reconcile", (SubscriptionReconciliationJobArgs{}).Kind()},
		{"r2.backup", (R2BackupJobArgs{}).Kind()},
	}
	for _, test := range tests {
		if test.kind != test.got {
			t.Fatalf("kind = %q, want %q", test.got, test.kind)
		}
	}
}
