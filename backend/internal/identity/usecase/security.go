package usecase

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"time"
)

type AuditEvent struct {
	ActorID, Action, Resource string
	CreatedAt                 time.Time
}

type CookiePolicy struct {
	Secure, HttpOnly bool
	SameSite         string
}

var SessionCookiePolicy = CookiePolicy{Secure: true, HttpOnly: true, SameSite: "Lax"}

func NewCSRFToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer)
}

func VerifyCSRF(expected, received string) bool {
	if expected == "" || received == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(received)) == 1
}

func StepUpTokenValid(issuedAt, now time.Time, lifetime time.Duration) bool {
	return !issuedAt.IsZero() && !now.Before(issuedAt) && now.Sub(issuedAt) <= lifetime
}
