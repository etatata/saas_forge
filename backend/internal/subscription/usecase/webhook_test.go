package usecase

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestWebhookSignatureVerification(t *testing.T) {
	payload, secret := []byte(`{"id":"evt_1"}`), "secret"
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	signature := hex.EncodeToString(mac.Sum(nil))
	if !VerifyWebhookSignature(payload, signature, secret) {
		t.Fatal("valid webhook signature rejected")
	}
	if VerifyWebhookSignature(payload, signature+"0", secret) {
		t.Fatal("invalid webhook signature accepted")
	}
}
