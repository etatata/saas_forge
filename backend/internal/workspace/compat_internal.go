package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"saasforge.local/backend/internal/kernel"
)

var (
	ErrUnauthenticated = kernel.ErrUnauthenticated
	ErrInvalid         = kernel.ErrInvalid
	ErrConflict        = kernel.ErrConflict
	ErrForbidden       = kernel.ErrForbidden
)

const Merchant = kernel.Merchant

func NewID() string { return kernel.NewID() }
func newToken() string {
	var raw [32]byte
	if _, e := rand.Read(raw[:]); e != nil {
		panic("secure random unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(raw[:])
}
func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
