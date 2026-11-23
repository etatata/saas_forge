package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/assets/facts"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

// AssetsConfig binds both domains to the same authorized transaction.
func AssetsConfig(auth *identity.Service, transactions WorkspaceTransactions, projects *creation.Service) assets.Config {
	if auth == nil || transactions == nil {
		return assets.Config{}
	}
	config := assetmerchant.Config(transactions, auth.Origin(identity.Merchant), func(tx *sql.Tx) facts.Projects {
		if projects == nil {
			return nil
		}
		return creationstore.Projects(tx, projects)
	})
	config.Transactions = func(ctx context.Context, session identity.Session, wid string, fn func(facts.Store) error) error {
		return transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
			var bridge facts.Projects
			if projects != nil {
				bridge = creationstore.Projects(tx, projects)
			}
			return fn(projectQuoteStore{Store: assetmerchant.New(tx, bridge), tx: tx, projects: projects})
		})
	}
	return config
}

type projectQuoteStore struct {
	*assetmerchant.Store
	tx       *sql.Tx
	projects *creation.Service
}

func (s projectQuoteStore) ReviewProjectQuotes(ctx context.Context, wid, project string, revision int64, at time.Time) (facts.QuoteReview, error) {
	out := facts.QuoteReview{Status: "checked", Scopes: []facts.QuoteReviewScope{}}
	if s.projects == nil {
		return out, assets.ErrUnavailable
	}
	current, err := s.projects.CurrentQuoteScopesTx(ctx, creationstore.New(s.tx, creationstore.References{}), wid, project)
	if err != nil {
		return facts.QuoteReview{}, assets.ErrUnavailable
	}
	scopes := []billing.CurrentQuoteScope{}
	store := billingstore.New(s.tx)
	for _, task := range current.Tasks {
		for _, intent := range task.Intents {
			scopes = append(scopes, billing.CurrentQuoteScope{RequestID: task.RequestID, VideoTaskID: task.VideoTaskID, Stage: intent.Stage, ConfirmationID: intent.ConfirmationID, Kind: "stage"})
		}

		increment, found, err := billing.IncrementQuoteScopeTx(ctx, store, wid, project, task.RequestID, task.VideoTaskID, current.DocumentRevision, current.DocumentDigest)
		if err != nil {
			return facts.QuoteReview{}, assets.ErrUnavailable
		}
		if found {
			scopes = append(scopes, increment)
		}
	}
	review, err := billing.ReviewProjectQuotesTx(ctx, store, wid, project, revision, scopes, at)
	if err != nil {
		return facts.QuoteReview{}, assets.ErrUnavailable
	}
	if review.Unverifiable {
		out.Status = "unverifiable"
	}
	for _, scope := range review.Scopes {
		out.Scopes = append(out.Scopes, facts.QuoteReviewScope{RequestID: scope.RequestID, VideoTaskID: scope.VideoTaskID, Stage: scope.Stage, Kind: scope.Kind, QuoteID: scope.QuoteID, ProjectRevision: scope.ProjectRevision, Reasons: scope.Reasons})
	}
	return out, nil
}
