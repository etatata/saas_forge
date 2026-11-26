package notification

import "sync"

type Message struct {
	ID        string
	Kind      string
	Locale    string
	Recipient string
	Payload   map[string]string
	Attempts  int
	Subject   string `json:"-"`
	Body      string `json:"-"`
}

type Outbox struct {
	mu       sync.Mutex
	pending  []Message
	receipts map[string]Receipt
}

type Receipt struct {
	MessageID, Status, Error string
	Attempts                 int
}

func (o *Outbox) Enqueue(message Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.receipts == nil {
		o.receipts = map[string]Receipt{}
	}
	if receipt, ok := o.receipts[message.ID]; ok && receipt.Status == "delivered" {
		return
	}
	for _, pending := range o.pending {
		if pending.ID == message.ID {
			return
		}
	}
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
	if o.receipts == nil {
		o.receipts = map[string]Receipt{}
	}
	o.receipts[message.ID] = Receipt{MessageID: message.ID, Status: "processing", Attempts: message.Attempts}
	return message, true
}

func (o *Outbox) Requeue(message Message) bool {
	if message.Attempts >= 3 {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.pending = append(o.pending, message)
	if o.receipts == nil {
		o.receipts = map[string]Receipt{}
	}
	o.receipts[message.ID] = Receipt{MessageID: message.ID, Status: "retrying", Attempts: message.Attempts}
	return true
}

func (o *Outbox) RecordDelivery(messageID, deliveryError string) Receipt {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.receipts == nil {
		o.receipts = map[string]Receipt{}
	}
	receipt := o.receipts[messageID]
	receipt.MessageID = messageID
	if deliveryError == "" {
		receipt.Status = "delivered"
	} else {
		receipt.Status, receipt.Error = "failed", deliveryError
	}
	o.receipts[messageID] = receipt
	return receipt
}
