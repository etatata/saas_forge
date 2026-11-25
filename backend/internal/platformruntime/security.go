package platformruntime

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

func VerifySignedSession(value, secret string) bool {
	parts := strings.SplitN(value, ".", 2)
	if len(parts) != 2 || parts[0] == "" || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(parts[0]))
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(parts[1])) == 1
}

func SignSession(id, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(id))
	return id + "." + hex.EncodeToString(mac.Sum(nil))
}

func SignAdminSession(id, role, secret string) string { return SignSession(id+":"+role, secret) }

func VerifyAdminSession(value, secret, requiredRole string) bool {
	if !VerifySignedSession(value, secret) {
		return false
	}
	parts := strings.SplitN(value, ".", 2)
	identity := strings.SplitN(parts[0], ":", 2)
	return len(identity) == 2 && (requiredRole == "" || identity[1] == requiredRole || identity[1] == "owner")
}

func AdminSessionActor(value, secret, requiredRole string) (string, bool) {
	if !VerifyAdminSession(value, secret, requiredRole) {
		return "", false
	}
	parts := strings.SplitN(value, ".", 2)
	identity := strings.SplitN(parts[0], ":", 2)
	if len(identity) != 2 || identity[0] == "" {
		return "", false
	}
	return identity[0], true
}
