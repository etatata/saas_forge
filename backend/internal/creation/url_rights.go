package creation

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrURLCandidateRightsMissing = errors.New("url candidate rights facts missing")
	ErrURLCandidateRightsExpired = errors.New("url candidate rights facts expired")
	ErrURLCandidateRightsDrift   = errors.New("url candidate rights source drift")
)

// URLCandidateRights is the server-side fact set required before a fetched URL
// candidate can be used as a production input. It carries no page content.
type URLCandidateRights struct {
	SourceURL   string    `json:"sourceUrl"`
	Purpose     string    `json:"purpose"`
	Region      string    `json:"region"`
	EvidenceRef string    `json:"evidenceRef"`
	ConfirmedAt time.Time `json:"confirmedAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Confirmed   bool      `json:"confirmed"`
}

// ConfirmURLCandidateRights validates exact, current rights facts. A true
// result permits a later application transaction to record the confirmation.
func ConfirmURLCandidateRights(candidate URLCandidate, facts URLCandidateRights, now time.Time) error {
	if candidate.RequestedURL == "" || candidate.FinalURL == "" || !candidate.RightsPending {
		return ErrURLCandidateRightsMissing
	}
	if facts.SourceURL != candidate.FinalURL {
		return ErrURLCandidateRightsDrift
	}
	if !facts.Confirmed || strings.TrimSpace(facts.Purpose) == "" || strings.TrimSpace(facts.Region) == "" || strings.TrimSpace(facts.EvidenceRef) == "" || facts.ConfirmedAt.IsZero() || facts.ExpiresAt.IsZero() {
		return ErrURLCandidateRightsMissing
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if facts.ConfirmedAt.After(now) || !facts.ExpiresAt.After(now) {
		return ErrURLCandidateRightsExpired
	}
	return nil
}
