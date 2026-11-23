package catalog

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/catalog/facts"
	catalogadminstore "dianying.local/backend/internal/catalog/store/admin"
	catalogmerchantstore "dianying.local/backend/internal/catalog/store/merchant"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/testutil"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

const fixturePassword = "catalog-fixture-passphrase"

type fixture struct {
	t            *testing.T
	db           *sql.DB
	auth         *identity.Service
	transactions identityinfra.Transactions
	svc          *Service
	parameters   *platformconfig.Service
	now          *time.Time
}

func newFixture(t *testing.T, locales ...string) *fixture {
	t.Helper()
	db := testutil.MigratedDatabase(t)
	now := time.Now().UTC().Truncate(time.Second)
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), OperatorRef: "test:operator", MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Now: func() time.Time { return now }}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}

	parameters, err := platformconfigstore.NewService(transactions, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newCatalogService(transactions, Config{Parameters: parameters, EnabledLocales: locales, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, db: db, auth: auth, transactions: transactions, svc: svc, parameters: parameters, now: &now}
}

// admin provisions and logs in an admin holding exactly the given permissions.
func (f *fixture) admin(email string, permissions ...string) identity.Session {
	f.t.Helper()
	ctx := context.Background()
	e, err := f.auth.ProvisionAdmin(ctx, email, fixturePassword, permissions)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.db.Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *f.now, e.UserID); err != nil {
		f.t.Fatal(err)
	}
	u, _ := url.Parse(e.URI)
	*f.now = f.now.Add(30 * time.Second)
	code, _ := totp.GenerateCode(u.Query().Get("secret"), *f.now)
	session, _, err := f.auth.Login(ctx, identity.Admin, email, fixturePassword, code, "test")
	if err != nil {
		f.t.Fatal(err)
	}
	return session
}

func (f *fixture) publisher() identity.Session {
	return f.admin("publisher@example.test", identity.PermissionCatalogRead, identity.PermissionCatalogConfigure, identity.PermissionSkillPublish)
}

func (f *fixture) merchant(email string) (identity.Session, string) {
	f.t.Helper()
	ctx := context.Background()
	hash, _ := bcrypt.GenerateFromPassword([]byte(fixturePassword), 12)
	if _, err := f.db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,$2,$3,$4)", identity.NewID(), email, string(hash), *f.now); err != nil {
		f.t.Fatal(err)
	}
	session, _, err := f.auth.Login(ctx, identity.Merchant, email, fixturePassword, "", "test")
	if err != nil {
		f.t.Fatal(err)
	}
	w, err := f.auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		f.t.Fatal(err)
	}
	return session, w.ID
}

// chain presets catalog objects the 5.3/5.6 publish flows will own.
func (f *fixture) chain(actor identity.Session, c catalogtest.Chain) catalogtest.ChainIDs {
	f.t.Helper()
	ids, err := catalogtest.Publish(context.Background(), f.db, actor.UserID, c)
	if err != nil {
		f.t.Fatal(err)
	}
	return ids
}

func zhDraft() SkillDraft {
	workflow := "marketing_video"
	return SkillDraft{
		Workflow:      &workflow,
		Capabilities:  []string{"video.image_to_video"},
		Display:       map[string]SkillDisplay{"zh-CN": {Name: "营销视频", Description: "把商品卖点做成短视频。"}},
		Inputs:        []SkillInput{{Key: "prompt", Kind: "text", Required: true, Labels: map[string]string{"zh-CN": "创作提示词"}}},
		Confirmations: []SkillConfirmation{{Key: "script", Labels: map[string]string{"zh-CN": "确认脚本"}}},
	}
}

func missingSet(err error) map[string]bool {
	var blocked *PublishBlockedError
	out := map[string]bool{}
	if !errors.As(err, &blocked) {
		return nil
	}
	for _, m := range blocked.Missing {
		out[m.Code+":"+m.Field] = true
	}
	return out
}

type catalogTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

func newCatalogService(auth catalogTransactions, cfg Config) (*Service, error) {
	if cfg.AdminTransactions == nil && auth != nil {
		cfg.AdminTransactions = func(ctx context.Context, session identity.Session, permission string, fn func(AdminStore, string) error) error {
			return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error { return fn(catalogadminstore.New(tx), actor) })
		}
	}
	if cfg.MerchantTransactions == nil && auth != nil {
		cfg.MerchantTransactions = func(ctx context.Context, session identity.Session, wid string, fn func(facts.MerchantStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(catalogmerchantstore.New(tx)) })
		}
	}
	if cfg.Parameters == nil {
		service, err := platformconfigstore.NewService(auth, cfg.Now)
		if err != nil {
			return nil, err
		}
		cfg.Parameters = service
	}
	return New(cfg)
}
