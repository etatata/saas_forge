package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

func TestQuoteConfirmationAndWorkflowSubmissionShareOneTransaction(t *testing.T) {
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	now := func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("Q", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: now}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}

	hash, err := bcrypt.GenerateFromPassword([]byte("application-fixture-pass"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'application@example.test',$2,$3)`, identity.NewID(), string(hash), now()); err != nil {
		t.Fatal(err)
	}
	session, _, err := auth.Login(ctx, identity.Merchant, "application@example.test", "application-fixture-pass", "", "application")
	if err != nil {
		t.Fatal(err)
	}
	w, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	creationService := creationstore.NewService(transactions, now)
	var project string
	if err := transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = creationService.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), w.ID, session.UserID, "报价项目", "project-key")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, db, "application-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := catalogtest.Publish(ctx, db, actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	if err != nil {
		t.Fatal(err)
	}
	assetService := assets.New(AssetsConfig(auth, transactions, creationService), nil, nil, now)
	parameters, err := platformconfigstore.NewService(transactions, now)
	if err != nil {
		t.Fatal(err)
	}
	service := New(transactions, billingstore.NewService(transactions, now), creationService, assetService, parameters, now)
	if err := billingstore.NewService(transactions, now).Grant(ctx, session, w.ID, "application-grant", 100); err != nil {
		t.Fatal(err)
	}
	quote, err := service.CreateQuote(ctx, session, QuoteRequest{ID: "application-quote", WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if quote.MaxCredits != 10 {
		t.Fatalf("quote max=%d, want catalog price 10", quote.MaxCredits)
	}
	t.Run("quote retains complete published pricing lines", func(t *testing.T) {
		var raw []byte
		if err := db.QueryRow(`SELECT quote_snapshot->'lines' FROM billing_units WHERE business_key='quote:application-quote'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var lines []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &lines); err != nil || len(lines) != 1 {
			t.Fatalf("quote lost pricing lines: %s %v", raw, err)
		}
		for _, field := range []string{"capabilityVersionId", "capabilitySpec", "tierVersionId", "tierSpec", "priceVersionId", "creditsPerUnit", "quantity", "maxQuantity", "estimateCredits", "maxCredits"} {
			if len(lines[0][field]) == 0 || string(lines[0][field]) == "null" {
				t.Errorf("quote omitted immutable %s", field)
			}
		}
	})
	if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, quote.ID, "application-submit"); err != nil {
		t.Fatal(err)
	}
	var submissions, confirmed int
	if err := db.QueryRow(`SELECT count(*) FROM workflow_submissions WHERE workspace_id=$1 AND idempotency_key='application-submit'`, w.ID).Scan(&submissions); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM billing_units WHERE workspace_id=$1 AND business_key='quote:application-quote' AND quote_status='confirmed'`, w.ID).Scan(&confirmed); err != nil {
		t.Fatal(err)
	}
	if submissions != 1 || confirmed != 1 {
		t.Fatalf("submissions=%d confirmed=%d", submissions, confirmed)
	}
	t.Run("caller cannot override published price", func(t *testing.T) {
		_, err := service.CreateQuote(ctx, session, QuoteRequest{ID: "forged-amount", WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1", EstimateCredits: 1, MaxCredits: 1})
		if !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("caller supplied Credits accepted: %v", err)
		}
	})
	t.Run("quote retry preserves original expiry", func(t *testing.T) {
		again, err := service.CreateQuote(ctx, session, QuoteRequest{ID: quote.ID, WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1"})
		if err != nil || !again.ExpiresAt.Equal(quote.ExpiresAt) || again.Status != "confirmed" {
			t.Fatalf("changed receipt: %+v %v", again, err)
		}
	})
	t.Run("same amount different scope is a conflict", func(t *testing.T) {
		_, err := service.CreateQuote(ctx, session, QuoteRequest{ID: quote.ID, WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1", Scope: []byte(`{"stage":"changed"}`)})
		if !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("changed scope accepted: %v", err)
		}
	})
	t.Run("same quote different confirmation keys", func(t *testing.T) {
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, quote.ID, "second-submit-key"); err != nil {
			t.Fatalf("duplicate quote failed: %v", err)
		}
	})
	t.Run("reused key different quote rolls back", func(t *testing.T) {
		q, err := service.CreateQuote(ctx, session, QuoteRequest{ID: "different-quote", WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1"})
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, q.ID, "application-submit"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("mismatched key accepted: %v", err)
		}
		var state string
		if err := db.QueryRow(`SELECT quote_status FROM billing_units WHERE business_key='quote:different-quote'`).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state != "open" {
			t.Fatalf("rejected submission consumed quote: %s", state)
		}
	})
	t.Run("failed enqueue rolls back", func(t *testing.T) {
		q, err := service.CreateQuote(ctx, session, QuoteRequest{ID: "rollback-quote", WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE FUNCTION reject_workflow_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected enqueue failure'; END $$; CREATE TRIGGER reject_workflow BEFORE INSERT ON workflow_submissions FOR EACH ROW EXECUTE FUNCTION reject_workflow_enqueue()`); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER reject_workflow ON workflow_submissions`)
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, q.ID, "rollback-submit"); err == nil {
			t.Fatal("enqueue failure ignored")
		}
		balance, err := billingstore.NewService(transactions, now).GetBalance(ctx, session, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Available != 90 || balance.Reserved != 10 {
			t.Fatalf("failed enqueue changed money: %+v", balance)
		}
	})
	t.Run("stale project quote rejected", func(t *testing.T) {
		q, err := service.CreateQuote(ctx, session, QuoteRequest{ID: "stale-quote", WorkspaceID: w.ID, ProjectRef: project, TierID: ids.TierID, Quantity: "1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE projects SET revision=revision+1 WHERE id=$1`, project); err != nil {
			t.Fatal(err)
		}
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, q.ID, "stale-submit"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("stale quote accepted: %v", err)
		}
	})

	t.Run("replay resolves prior success after project changes", func(t *testing.T) {
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, quote.ID, "application-submit"); err != nil {
			t.Fatalf("committed receipt lost: %v", err)
		}
	})

	t.Run("marketing total retains its price on retry after publication", func(t *testing.T) {
		request := QuoteRequest{ID: "marketing-total", WorkspaceID: w.ID, ProjectRef: project, Lines: []QuoteLineRequest{{Key: "shot-b", TierID: ids.TierID, Quantity: "0.5", MaxQuantity: "0.5"}, {Key: "shot-a", TierID: ids.TierID, Quantity: "0.5", MaxQuantity: "1.1"}}}
		q, err := service.CreateQuote(ctx, session, request)
		if err != nil {
			t.Fatal(err)
		}
		if q.MaxCredits != 16 {
			t.Fatalf("total max=%d want16", q.MaxCredits)
		}
		newPrice := identity.NewID()
		if err := database.WithinTx(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.Exec(`INSERT INTO platform_tier_price_versions(id,price_id,version,credits_per_unit,unit,created_by,created_at) SELECT $1,price_id,version+1,20,unit,created_by,created_at FROM platform_tier_price_versions WHERE id=$2`, newPrice, ids.PriceVersionID); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE platform_tier_price_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, now(), newPrice); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE platform_tier_prices SET published_version_id=$1,latest_version=latest_version+1 WHERE id=$2`, newPrice, ids.PriceID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		// Reordering the same requested units is not a different quote request.
		request.Lines[0], request.Lines[1] = request.Lines[1], request.Lines[0]
		again, err := service.CreateQuote(ctx, session, request)
		if err != nil || again.MaxCredits != q.MaxCredits || !again.ExpiresAt.Equal(q.ExpiresAt) {
			t.Fatalf("price publication rewrote receipt: %+v %v", again, err)
		}
		request.ID = "marketing-total-next-price"
		next, err := service.CreateQuote(ctx, session, request)
		if err != nil || next.MaxCredits != 32 {
			t.Fatalf("new quote ignored new published price: %+v %v", next, err)
		}
		if err := service.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, q.ID, "marketing-total-submit"); err != nil {
			t.Fatal(err)
		}
		var reservations int
		var amount int64
		if err := db.QueryRow(`SELECT count(*),sum(amount) FROM billing_reservations WHERE business_key='quote:marketing-total'`).Scan(&reservations, &amount); err != nil {
			t.Fatal(err)
		}
		if reservations != 1 || amount != 16 {
			t.Fatalf("total split into reservations: count=%d amount=%d", reservations, amount)
		}
	})

}
