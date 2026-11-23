package billing

import (
	"bytes"
	"crypto/sha256"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"fmt"
	"sort"
)

// QuoteLineSelection contains user choices, never caller-supplied prices.
type QuoteLineSelection struct {
	Key         string          `json:"key"`
	TierID      string          `json:"tierId"`
	Quantity    string          `json:"quantity"`
	MaxQuantity string          `json:"maxQuantity"`
	Scope       json.RawMessage `json:"scope"`
}

func canonicalQuoteObject(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if _, err := quoteObject(raw); err != nil {
		return nil, err
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		return nil, kernel.ErrInvalid
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return nil, kernel.ErrInvalid
	}
	return encoded, nil
}

// QuoteRequestHash excludes changing catalog/parameter facts. A retry of the
// same selection returns the original quote even after a new price publication.
func QuoteRequestHash(project string, scope json.RawMessage, lines []QuoteLineSelection, confirmation ...string) (string, error) {
	var intent string
	if len(confirmation) > 1 {
		return "", kernel.ErrInvalid
	}
	if len(confirmation) == 1 {
		intent = confirmation[0]
	}
	if intent != "" && !quoteIdentity.MatchString(intent) {
		return "", kernel.ErrInvalid
	}
	if !quoteIdentity.MatchString(project) || len(lines) == 0 || len(lines) > 10000 {
		return "", kernel.ErrInvalid
	}
	normalized := append([]QuoteLineSelection(nil), lines...)
	seen := map[string]bool{}
	for i, line := range normalized {
		if !quoteKey.MatchString(line.Key) || !quoteIdentity.MatchString(line.TierID) || seen[line.Key] {
			return "", kernel.ErrInvalid
		}
		seen[line.Key] = true
		quantity, err := positiveQuantity(line.Quantity)
		if err != nil {
			return "", err
		}
		if line.MaxQuantity == "" {
			line.MaxQuantity = line.Quantity
		}
		maximum, err := positiveQuantity(line.MaxQuantity)
		if err != nil || maximum.Cmp(quantity) < 0 {
			return "", kernel.ErrInvalid
		}
		line.Quantity = canonicalQuantity(line.Quantity)
		line.MaxQuantity = canonicalQuantity(line.MaxQuantity)
		line.Scope, err = canonicalQuoteObject(line.Scope)
		if err != nil {
			return "", err
		}
		normalized[i] = line
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].Key < normalized[j].Key })
	canonicalScope, err := canonicalQuoteObject(scope)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(struct {
		Schema         int                  `json:"schema"`
		Project        string               `json:"project"`
		Scope          json.RawMessage      `json:"scope"`
		Lines          []QuoteLineSelection `json:"lines"`
		ConfirmationID string               `json:"confirmationId,omitempty"`
	}{1, project, canonicalScope, normalized, intent})
	if err != nil {
		return "", kernel.ErrInvalid
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}
