package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
)

// TierPriceSnapshot 只包含已发布的能力/档位/价格事实，不含供应商或模型。
type TierPriceSnapshot = facts.TierPriceSnapshot

func ReadTierPriceSnapshot(ctx context.Context, store facts.TierPriceReader, tierID string) (TierPriceSnapshot, error) {
	if !validUUID(tierID) {
		return TierPriceSnapshot{}, identity.ErrInvalid
	}
	if err := store.LockPublishedTier(ctx, tierID); err != nil {
		return TierPriceSnapshot{}, err
	}
	return store.ReadPublishedTier(ctx, tierID)
}
