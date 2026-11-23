package usecase

import "testing"

func TestCSRFTokenRequiresExactMatch(t *testing.T) {
	token := NewCSRFToken()
	if !VerifyCSRF(token, token) {
		t.Fatal("matching csrf token rejected")
	}
	if VerifyCSRF(token, token+"x") {
		t.Fatal("modified csrf token accepted")
	}
	if !SessionCookiePolicy.Secure || !SessionCookiePolicy.HttpOnly {
		t.Fatal("session cookie policy is insecure")
	}
}
