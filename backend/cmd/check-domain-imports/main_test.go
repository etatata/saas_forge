package main

import "testing"

func TestCanonicalRelationsHaveSingleOwner(t *testing.T) {
	owners := registeredTableOwners()
	for _, table := range []string{
		"users", "workspace_members", "credit_ledger", "payment_webhook_events",
		"ai_attempts", "notification_outbox", "content_entries", "storage_objects",
	} {
		owner, ok := owners[table]
		if !ok || owner.owner == "" || owner.kind != "table" {
			t.Fatalf("canonical relation %q has no table owner: %#v", table, owner)
		}
	}
}

func TestCanonicalMigrationDirectoryIsChecked(t *testing.T) {
	if checkMigrationOwnership("../../..") {
		t.Fatal("canonical migrations violate the registered ownership manifest")
	}
}
