// Package kernel contains infrastructure primitives shared by domain modules.
// It deliberately has no database or business-domain dependencies.
package kernel

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

type Domain string

const (
	Merchant Domain = "merchant"
	Admin    Domain = "admin"
)

// Actor is the minimum request identity that a domain may carry between
// application boundaries. It is not an authorization decision; callers must
// still re-read the live session and membership in their transaction.
type Actor struct {
	Domain      Domain
	UserID      string
	WorkspaceID string
}

type Clock func() time.Time

var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrInvalid         = errors.New("invalid input")
	ErrRateLimited     = errors.New("rate limited")
)

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("secure random unavailable")
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func NowUTC() time.Time { return time.Now().UTC() }
