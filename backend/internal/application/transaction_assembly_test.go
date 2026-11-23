package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
)

type deniedTransactions struct{ err error }

func (d deniedTransactions) WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error {
	return d.err
}
func (d deniedTransactions) WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error {
	return d.err
}

// No identity Service or pool is available here. Every public path must preserve
// the transaction owner's authorization rejection before any SQL adapter runs.
func TestExplicitTransactionOwnerRejectsAllAssembledEntryPoints(t *testing.T) {
	denied := errors.New("authorization revoked while waiting")
	tx := deniedTransactions{err: denied}
	ctx := context.Background()
	session := identity.Session{}
	bill := billingstore.NewService(tx, nil)
	parameters, err := platformconfigstore.NewService(tx, nil)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalogstore.NewService(tx, catalog.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := New(tx, bill, creation.New(nil, nil), assets.New(assets.Config{}, nil, nil, nil), parameters, nil)
	cases := []struct {
		name string
		call func() error
	}{
		{"billing grant", func() error { return bill.Grant(ctx, session, "workspace", "grant", 10) }},
		{"platform parameters", func() error { _, err := parameters.ListOperationParameters(ctx, session); return err }},
		{"catalog list", func() error { _, err := cat.ListSkills(ctx, session, catalog.SkillQuery{}); return err }},
		{"quote creation", func() error {
			_, err := service.CreateQuote(ctx, session, QuoteRequest{WorkspaceID: "workspace", ProjectRef: "project"})
			return err
		}},
		{"quote confirmation", func() error {
			return service.ConfirmQuoteAndSubmit(ctx, session, "workspace", "project", "quote", "key")
		}},
		{"input admission", func() error {
			_, err := service.SubmitInput(ctx, session, "workspace", creation.AdmissionInput{})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, denied) {
				t.Fatalf("authorization result replaced or bypassed: %v", err)
			}
		})
	}
	if err := billingstore.NewService(nil, nil).Grant(ctx, session, "workspace", "grant", 10); !errors.Is(err, billing.ErrUnavailable) {
		t.Fatalf("missing tx owner: %v", err)
	}
}

func (d deniedTransactions) RevalidateWorkspaceTx(context.Context, *sql.Tx, identity.Session, string) error {
	return d.err
}
