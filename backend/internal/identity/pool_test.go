package identity

import "testing"

func TestPoolBudgetRejectsOvercommitAndInvalidLimits(t *testing.T) {
	for _, tc := range []struct{ key, value string }{{"MERCHANT_DB_MAX_OPEN_CONNS", "0"}, {"ADMIN_DB_MAX_OPEN_CONNS", "-1"}, {"WORKER_DB_MAX_OPEN_CONNS", "NaN"}, {"DB_CONNECTION_BUDGET", "10"}, {"DB_RESERVED_CONNECTIONS", "1"}} {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := poolLimit("merchant"); err == nil {
				t.Fatal("unsafe database pool configuration accepted")
			}
		})
	}
	for role, want := range map[string]int{"merchant": 10, "admin": 5, "worker": 5, "command": 2} {
		n, err := poolLimit(role)
		if err != nil || n != want {
			t.Fatal(role, n, err)
		}
	}
}
