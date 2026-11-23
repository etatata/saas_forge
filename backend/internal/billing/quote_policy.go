package billing

import "time"

// QuoteExpiresAt applies the shared validity policy to the caller's current
// trusted instant. Replaying a quote retains its persisted expiry instead.
func QuoteExpiresAt(issuedAt time.Time) time.Time {
	return issuedAt.UTC().Add(15 * time.Minute)
}
