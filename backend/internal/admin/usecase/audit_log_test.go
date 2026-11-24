package usecase

import "testing"

func TestAuditLogRequiresActorActionAndReason(t *testing.T) {
	log := &AuditLog{}
	if log.Record(Event{ActorID: "admin", Action: "provider.activate", Reason: "rollout"}) != true {
		t.Fatal("valid event rejected")
	}
	if log.Record(Event{ActorID: "admin", Action: "provider.activate"}) {
		t.Fatal("event without reason accepted")
	}
	if len(log.Events()) != 1 {
		t.Fatal("unexpected audit event count")
	}
}
