package usecase

import "sync"

type Event struct{ ActorID, Action, Resource, Reason string }

type AuditLog struct {
	mu     sync.Mutex
	events []Event
}

func (l *AuditLog) Record(event Event) bool {
	if event.ActorID == "" || event.Action == "" || event.Reason == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
	return true
}

func (l *AuditLog) Events() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := make([]Event, len(l.events))
	copy(result, l.events)
	return result
}
