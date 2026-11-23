package assets

import (
	"encoding/json"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/kernel"
)

type WorkProductFacts struct {
	Price           string     `json:"price,omitempty"`
	Currency        string     `json:"currency,omitempty"`
	SalesStatus     string     `json:"salesStatus,omitempty"`
	PromotionEndsAt *time.Time `json:"promotionEndsAt,omitempty"`
}

type WorkProductChange struct {
	ProfileID        string           `json:"profileId"`
	SnapshotID       string           `json:"snapshotId"`
	CurrentVersionID string           `json:"currentVersionId"`
	Name             string           `json:"name"`
	Before           WorkProductFacts `json:"before"`
	Current          WorkProductFacts `json:"current"`
	PromotionExpired bool             `json:"promotionExpired"`
}

// CompareWorkProductFacts projects only the merchant facts used by delivery policy.
func CompareWorkProductFacts(pairs []facts.WorkProductPair, at time.Time) ([]WorkProductChange, error) {
	changes := []WorkProductChange{}
	for _, pair := range pairs {
		before, _, err := readWorkProductFacts(pair.Snapshot)
		if err != nil {
			return nil, err
		}
		current, name, err := readWorkProductFacts(pair.Current)
		if err != nil {
			return nil, err
		}
		expired := promotionExpired(before.PromotionEndsAt, at) || promotionExpired(current.PromotionEndsAt, at)
		if !expired && before.Price == current.Price && before.Currency == current.Currency && before.SalesStatus == current.SalesStatus &&
			samePromotionDeadline(before.PromotionEndsAt, current.PromotionEndsAt) {
			continue
		}
		changes = append(changes, WorkProductChange{ProfileID: pair.ProfileID, SnapshotID: pair.SnapshotID, CurrentVersionID: pair.CurrentVersionID,
			Name: name, Before: before, Current: current, PromotionExpired: expired})
	}
	return changes, nil
}

func promotionExpired(deadline *time.Time, at time.Time) bool {
	return deadline != nil && !at.Before(*deadline)
}

func samePromotionDeadline(before, current *time.Time) bool {
	if before == nil || current == nil {
		return before == current
	}
	return before.Equal(*current)
}

func readWorkProductFacts(raw json.RawMessage) (WorkProductFacts, string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return WorkProductFacts{}, "", kernel.ErrConflict
	}
	// Older product records could carry loosely typed values. Use only fields
	// with known meanings, and leave unavailable values absent in the comparison.
	var out WorkProductFacts
	var name string
	for key, target := range map[string]*string{"name": &name, "price": &out.Price, "currency": &out.Currency, "salesStatus": &out.SalesStatus} {
		_ = json.Unmarshal(fields[key], target)
	}
	if err := json.Unmarshal(fields["promotionEndsAt"], &out.PromotionEndsAt); err != nil {
		out.PromotionEndsAt = nil
	}
	return out, name, nil
}
