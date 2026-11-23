package usecase

import "testing"

func TestRedactDoesNotExposeProviderSecret(t *testing.T) {
	if got := Redact("sk_live_123456"); got != "sk****56" {
		t.Fatalf("redaction = %s", got)
	}
	if got := Redact("abcd"); got != "****" {
		t.Fatalf("short secret = %s", got)
	}
}
