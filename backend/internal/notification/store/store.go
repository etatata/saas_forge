// Package store contains the PostgreSQL adapter for the notification outbox.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/notification"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct{ q Querier }

var ErrIdempotencyConflict = errors.New("notification idempotency payload conflicts with existing message")

func New(q Querier) *Store { return &Store{q: q} }

// Get reads one canonical outbox message for a worker delivery attempt.
func (s *Store) Get(ctx context.Context, messageID string) (notification.Message, error) {
	if s == nil || s.q == nil {
		return notification.Message{}, errors.New("notification repository is required")
	}
	if messageID == "" {
		return notification.Message{}, errors.New("notification message ID is required")
	}
	var message notification.Message
	var payload []byte
	if err := s.q.QueryRow(ctx, `
		SELECT id::text, kind, locale, recipient, payload, attempts
		FROM notification_outbox
		WHERE id = $1::uuid`, messageID).Scan(
		&message.ID, &message.Kind, &message.Locale, &message.Recipient, &payload, &message.Attempts,
	); err != nil {
		return notification.Message{}, err
	}
	if err := json.Unmarshal(payload, &message.Payload); err != nil {
		return notification.Message{}, errors.New("invalid notification payload in database")
	}
	return message, nil
}

func (s *Store) Enqueue(ctx context.Context, message notification.Message) (notification.Message, error) {
	if s == nil || s.q == nil {
		return notification.Message{}, errors.New("notification repository is required")
	}
	if message.Kind == "" || message.Recipient == "" {
		return notification.Message{}, errors.New("notification kind and recipient are required")
	}
	if message.Locale == "" {
		message.Locale = "zh-CN"
	}
	payload, err := json.Marshal(message.Payload)
	if err != nil {
		return notification.Message{}, fmt.Errorf("marshal notification payload: %w", err)
	}
	var result notification.Message
	var rawPayload []byte
	var status string
	var sentAt, availableAt time.Time
	if message.ID == "" {
		err = s.q.QueryRow(ctx, `
			INSERT INTO notification_outbox (kind, locale, recipient, payload)
			VALUES ($1, $2, $3, $4)
			RETURNING id::text, kind, locale, recipient, payload, status, attempts, available_at, sent_at`,
			message.Kind, message.Locale, message.Recipient, payload,
		).Scan(&result.ID, &result.Kind, &result.Locale, &result.Recipient, &rawPayload, &status, &result.Attempts, &availableAt, &sentAt)
	} else {
		err = s.q.QueryRow(ctx, `
			INSERT INTO notification_outbox (id, kind, locale, recipient, payload)
			VALUES ($1::uuid, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET id = notification_outbox.id
			RETURNING id::text, kind, locale, recipient, payload, status, attempts, available_at, sent_at`,
			message.ID, message.Kind, message.Locale, message.Recipient, payload,
		).Scan(&result.ID, &result.Kind, &result.Locale, &result.Recipient, &rawPayload, &status, &result.Attempts, &availableAt, &sentAt)
	}
	if err != nil {
		return notification.Message{}, err
	}
	if len(rawPayload) > 0 && json.Unmarshal(rawPayload, &result.Payload) != nil {
		return notification.Message{}, errors.New("invalid notification payload in database")
	}
	if message.ID != "" && (result.Kind != message.Kind || result.Locale != message.Locale || result.Recipient != message.Recipient || string(rawPayload) != string(payload)) {
		return notification.Message{}, ErrIdempotencyConflict
	}
	return result, nil
}

func (s *Store) Claim(ctx context.Context, owner string, lease time.Duration) (notification.Message, bool, error) {
	if owner == "" || lease <= 0 {
		return notification.Message{}, false, errors.New("notification claim owner and lease are required")
	}
	var message notification.Message
	var payload []byte
	var availableAt time.Time
	var status string
	err := s.q.QueryRow(ctx, `
		UPDATE notification_outbox
		SET status = 'processing', attempts = attempts + 1, lease_owner = $1, lease_until = now() + ($2 * interval '1 second')
		WHERE id = (
			SELECT id FROM notification_outbox
			WHERE status IN ('pending', 'retrying')
			  AND available_at <= now()
			  AND (lease_until IS NULL OR lease_until <= now())
			ORDER BY available_at, created_at
			FOR UPDATE SKIP LOCKED LIMIT 1
		)
		RETURNING id::text, kind, locale, recipient, payload, status, attempts, available_at`,
		owner, lease.Seconds(),
	).Scan(&message.ID, &message.Kind, &message.Locale, &message.Recipient, &payload, &status, &message.Attempts, &availableAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.Message{}, false, nil
	}
	if err != nil {
		return notification.Message{}, false, err
	}
	_ = status
	if err := json.Unmarshal(payload, &message.Payload); err != nil {
		return notification.Message{}, false, err
	}
	return message, true, nil
}

func (s *Store) RecordDelivery(ctx context.Context, messageID, deliveryErr string) error {
	if messageID == "" {
		return errors.New("notification message ID is required")
	}
	status := "delivered"
	if deliveryErr != "" {
		status = "retrying"
	}
	_, err := s.q.Exec(ctx, `
		UPDATE notification_outbox
		SET status = $2, available_at = CASE WHEN $2 = 'retrying' THEN now() + interval '1 minute' ELSE available_at END,
		    sent_at = CASE WHEN $2 = 'delivered' THEN now() ELSE sent_at END,
		    delivered_at = CASE WHEN $2 = 'delivered' THEN now() ELSE delivered_at END,
		    lease_owner = NULL, lease_until = NULL
		WHERE id = $1::uuid`, messageID, status)
	return err
}

func (s *Store) RequeueExpired(ctx context.Context) error {
	_, err := s.q.Exec(ctx, `
		UPDATE notification_outbox
		SET status = 'retrying', lease_owner = NULL, lease_until = NULL, available_at = now()
		WHERE status = 'processing' AND lease_until <= now()`)
	return err
}
