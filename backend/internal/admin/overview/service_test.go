package overview

import (
	"context"
	"testing"
)

func TestReadFiltersDestinationsByPermission(t *testing.T) {
	service := NewService(func(_ context.Context, _ string, permission string) bool {
		return permission == "user.read"
	})

	result, err := service.Read(context.Background(), "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Destinations) != 2 || result.Destinations[0].SectionKey != "workspaces" || result.Destinations[1].SectionKey != "users" {
		t.Fatalf("destinations=%#v", result.Destinations)
	}
	if len(result.Attention) != 0 || len(result.Health) != 0 || len(result.Recent) != 0 {
		t.Fatalf("unexpected sensitive summaries: %#v", result)
	}
}

func TestReadReportsUnavailableSourcesWithoutSensitiveCounts(t *testing.T) {
	service := NewService(func(_ context.Context, _ string, permission string) bool {
		return permission == "operation.read"
	})

	result, err := service.Read(context.Background(), "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Health) != 1 || result.Health[0].Status != StatusUnavailable {
		t.Fatalf("health=%#v", result.Health)
	}
	if result.Health[0].Count != nil || result.Health[0].SummaryParams != nil {
		t.Fatalf("sensitive unavailable summary=%#v", result.Health[0])
	}
}
