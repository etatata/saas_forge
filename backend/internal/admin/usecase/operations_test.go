package usecase

import "testing"

func TestOperationsRequireReasonAndAreIdempotent(t *testing.T) {
	service := NewOperations()
	if _, err := service.Record("admin-1", "credits.adjust", "workspace-1", "客服补偿", "adjust-1"); err != nil {
		t.Fatal(err)
	}
	first, err := service.Record("admin-1", "credits.adjust", "workspace-1", "客服补偿", "adjust-1")
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "recorded" || len(service.List()) != 1 {
		t.Fatalf("operation was not idempotent: %#v", service.List())
	}
	if _, err := service.Record("admin-1", "credits.adjust", "workspace-1", "", "adjust-2"); err != ErrInvalidOperation {
		t.Fatalf("missing reason error = %v", err)
	}
}
