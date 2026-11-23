package notification

import "sync"

type Message struct {
	ID        string
	Kind      string
	Locale    string
	Recipient string
	Payload   map[string]string
	Attempts  int
}

type Outbox struct {
	mu      sync.Mutex
	pending []Message
}

func (o *Outbox) Enqueue(message Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.pending = append(o.pending, message)
}

func (o *Outbox) Pending() []Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	result := make([]Message, len(o.pending))
	copy(result, o.pending)
	return result
}

func (o *Outbox) Claim() (Message, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pending) == 0 {
		return Message{}, false
	}
	message := o.pending[0]
	o.pending = o.pending[1:]
	message.Attempts++
	return message, true
}

func (o *Outbox) Requeue(message Message) bool {
	if message.Attempts >= 3 {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.pending = append(o.pending, message)
	return true
}
