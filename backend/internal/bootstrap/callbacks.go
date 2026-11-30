package bootstrap

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"saasforge.local/backend/internal/ai/provider"
	paymentstore "saasforge.local/backend/internal/payment/store"
)

type PaymentCallbackHandler interface {
	Handle(context.Context, string, string, []byte) error
}

type AICallbackHandler interface {
	Handle(context.Context, string, string, []byte) error
	HandleProvider(context.Context, string, http.Header, []byte) error
}

type paymentCallbackHandler struct {
	store  *paymentstore.Store
	secret string
}

func newPaymentCallbackHandler(store *paymentstore.Store, secret string) PaymentCallbackHandler {
	return &paymentCallbackHandler{store: store, secret: strings.TrimSpace(secret)}
}

func (h *paymentCallbackHandler) Handle(ctx context.Context, signature, eventID string, payload []byte) error {
	if h == nil || h.store == nil || h.secret == "" || eventID == "" || len(payload) == 0 {
		return errors.New("payment callback is not configured")
	}
	if !validSignature(h.secret, signature, payload) {
		return errors.New("payment callback signature is invalid")
	}
	_, err := h.store.RecordWebhook(ctx, paymentstore.WebhookInput{Provider: "stripe", EventID: eventID, Payload: payload})
	return err
}

type aiCallbackHandler struct{ registry *provider.Registry }

func newAICallbackHandler(registry *provider.Registry) AICallbackHandler {
	return &aiCallbackHandler{registry: registry}
}

func (h *aiCallbackHandler) Handle(ctx context.Context, providerKey, signature string, payload []byte) error {
	if h == nil || h.registry == nil || providerKey == "" || len(payload) == 0 {
		return errors.New("AI callback is not configured")
	}
	adapter, ok := h.registry.Resolve(providerKey)
	if !ok {
		return errors.New("AI provider is not configured")
	}
	event, err := adapter.VerifyCallback(ctx, provider.Callback{Payload: payload, Signature: signature})
	if err != nil {
		return err
	}
	if event.EventID == "" {
		return errors.New("AI callback event ID is required")
	}
	return nil
}

func (h *aiCallbackHandler) HandleProvider(ctx context.Context, providerKey string, headers http.Header, payload []byte) error {
	if h == nil || h.registry == nil {
		return errors.New("AI callback is not configured")
	}
	adapter, ok := h.registry.Resolve(providerKey)
	if !ok {
		return errors.New("AI provider is not configured")
	}
	values := make(map[string]string, len(headers))
	for key, value := range headers {
		if len(value) > 0 {
			values[strings.ToLower(key)] = value[0]
		}
	}
	event, err := adapter.VerifyCallback(ctx, provider.Callback{Payload: payload, Headers: values, Signature: values["x-provider-signature"]})
	if err != nil {
		return err
	}
	if event.EventID == "" {
		return errors.New("AI callback event ID is required")
	}
	return nil
}

func validSignature(secret, signature string, payload []byte) bool {
	signature = strings.TrimSpace(strings.TrimPrefix(signature, "sha256="))
	provided, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return subtle.ConstantTimeCompare(provided, mac.Sum(nil)) == 1
}
