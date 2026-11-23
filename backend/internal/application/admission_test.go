package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/assets"
	assetsstore "dianying.local/backend/internal/assets/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"golang.org/x/crypto/bcrypt"
)

type admissionFixture struct {
	service               *Service
	creation              *creation.Service
	auth                  *identity.Service
	transactions          identityinfra.Transactions
	db                    *sql.DB
	session               identity.Session
	wid, project, skillID string
	now                   func() time.Time
}

func admissionFixtureFor(t *testing.T, sources ...fs.FS) admissionFixture {
	t.Helper()
	finishTotal := testutil.FixturePhase(t, "admission.total")
	defer finishTotal()
	ctx := context.Background()
	var source fs.FS = migrations.Files
	if len(sources) > 1 {
		t.Fatal("one migration source expected")
	}
	var db *sql.DB
	if len(sources) == 0 {
		db = testutil.MigratedDatabase(t)
	} else {
		source = sources[0]
		db = testutil.Database(t)
		finishMigration := testutil.FixturePhase(t, "database.migrate")
		if err := database.Migrate(ctx, db, source); err != nil {
			t.Fatal(err)
		}
		finishMigration()
	}
	finishSeed := testutil.FixturePhase(t, "admission.seed")
	defer finishSeed()
	now := func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: now}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}

	hash, err := bcrypt.GenerateFromPassword([]byte("input-admission-fixture-only"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'admission@example.test',$2,$3)`, identity.NewID(), string(hash), now()); err != nil {
		t.Fatal(err)
	}
	session, _, err := auth.Login(ctx, identity.Merchant, "admission@example.test", "input-admission-fixture-only", "", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	w, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, db, "admission-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, db, actor, "marketing_video", "营销视频")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalogstore.NewService(transactions, catalog.Config{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	skillQuery := catalogstore.DraftSkillQuery(cat)
	if _, err := fs.Stat(source, "0103_catalog_production_profiles.sql"); errors.Is(err, fs.ErrNotExist) {
		// Historical migration fixtures must create their baseline with the
		// historical reader; the running application still requires all migrations.
		skillQuery = func(ctx context.Context, tx *sql.Tx, id string) (catalog.DraftSkill, error) {
			return cat.DraftSkillTx(ctx, historicalSkillReader{tx}, id)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	create, err := creationstore.NewService(transactions, now).WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(transactions, creationstore.ReferenceQueries{Skill: skillQuery}))
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err := transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), w.ID, session.UserID, "受理项目", "admission-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	asset := assets.New(AssetsConfig(auth, transactions, create), nil, nil, now)
	return admissionFixture{service: New(transactions, nil, create, asset, nil, now).WithAdmissionReferences(creationstore.ReferenceQueries{Skill: skillQuery, Mention: assetsstore.DraftMentionQuery}), creation: create, auth: auth, transactions: transactions, db: db, session: session, wid: w.ID, project: project, skillID: skill.SkillID, now: now}
}

// creationAt retains the frozen-input encryption configuration when a test moves
// only the domain clock. A bare service cannot inspect accepted private inputs.
func (f admissionFixture) creationAt(t *testing.T, now func() time.Time) *creation.Service {
	t.Helper()
	service, err := creationstore.NewService(f.transactions, now).WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(f.transactions, f.service.admissionReferences))
	if err != nil {
		t.Fatal(err)
	}
	return service
}
func (f admissionFixture) save(t *testing.T, id, prompt, revision string) creation.InputDraft {
	t.Helper()
	d, err := f.creation.SaveInput(context.Background(), f.session, f.wid, id, creation.InputWrite{ExpectedRevision: revision, Mode: "guided", Content: creation.InputContent{Prompt: prompt, Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{}}})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func TestSendingInputAdmitsOneTaskAndFreezesItsPrivateSource(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "request-draft", "不得出现在任务元数据里的合成正文", "0")
	request := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "send-one"}
	admitted, err := f.service.SubmitInput(ctx, f.session, f.wid, request)
	if err != nil {
		t.Fatal(err)
	}
	if admitted.RequestID == "" || admitted.VideoTaskID == "" || admitted.Kind != "single" || admitted.Status != "awaiting_confirmation" {
		t.Fatalf("admission=%+v", admitted)
	}
	f.save(t, draft.ID, "修改后的私有草稿不应覆盖已受理请求", draft.Revision)
	replay, err := f.service.SubmitInput(ctx, f.session, f.wid, request)
	if err != nil || replay.RequestID != admitted.RequestID || replay.VideoTaskID != admitted.VideoTaskID {
		t.Fatalf("resend created another task: %+v %v", replay, err)
	}
	var requests, tasks, events int
	for _, item := range []struct {
		query  string
		target *int
	}{{`SELECT count(*) FROM creation_requests`, &requests}, {`SELECT count(*) FROM creation_video_tasks`, &tasks}, {`SELECT count(*) FROM creation_task_events WHERE kind='admitted'`, &events}} {
		if err := f.db.QueryRow(item.query).Scan(item.target); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 1 || tasks != 1 || events != 1 {
		t.Fatalf("duplicated request/task/event: %d/%d/%d", requests, tasks, events)
	}
	var metadata string
	var body []byte
	if err := f.db.QueryRow(`SELECT row_to_json(r)::text,b.body_ciphertext FROM creation_requests r JOIN creation_request_bodies b ON b.workspace_id=r.workspace_id AND b.request_id=r.id WHERE r.id=$1`, admitted.RequestID).Scan(&metadata, &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(metadata, "不得出现在") || strings.Contains(string(body), "不得出现在") {
		t.Fatal("request body leaked into metadata/plaintext")
	}
	var original creation.InputContent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		original, err = f.creation.RequestInputTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, admitted.RequestID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if original.Prompt != "不得出现在任务元数据里的合成正文" {
		t.Fatalf("request did not freeze source: %+v", original)
	}
	request.Revision = "2"
	if _, err := f.service.SubmitInput(ctx, f.session, f.wid, request); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("same key changed payload accepted: %v", err)
	}
}

func TestStageIntentSurvivesRequotesAndExplicitNewIntentIsIdempotent(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "intent-input", "合成营销请求", "0")
	admitted, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "send"})
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(in creation.IntentInput, newIntent bool) (creation.StageIntent, error) {
		var out creation.StageIntent
		err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			var err error
			if newIntent {
				out, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, in)
			} else {
				out, err = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, in)
			}
			return err
		})
		return out, err
	}
	in := creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"}
	first, err := prepare(in, false)
	if err != nil {
		t.Fatal(err)
	}
	again, err := prepare(in, false)
	if err != nil || again.ConfirmationID != first.ConfirmationID {
		t.Fatalf("requote changed pending intent: %+v %v", again, err)
	}
	in.Key = "explicit-redo"
	next, err := prepare(in, true)
	if err != nil || next.ConfirmationID == first.ConfirmationID || next.Ordinal != "2" {
		t.Fatalf("explicit action did not create next intent: %+v %v", next, err)
	}
	replay, err := prepare(in, true)
	if err != nil || replay.ConfirmationID != next.ConfirmationID {
		t.Fatalf("explicit replay duplicated intent: %+v %v", replay, err)
	}
	var tasks, intents int
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_video_tasks`).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_confirmations`).Scan(&intents); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || intents != 2 {
		t.Fatalf("new intent changed task denominator: tasks=%d intents=%d", tasks, intents)
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return creationstore.Projects(tx, f.creation).AdoptProject(ctx, f.wid, f.project, func(int64) (bool, error) { return true, nil })
	}); err != nil {
		t.Fatal(err)
	}
	current, err := prepare(creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"}, false)
	if err != nil || current.ConfirmationID == next.ConfirmationID || current.ProjectRevision != "1" {
		t.Fatalf("project change reused stale intent: %+v %v", current, err)
	}
}

func TestAdmissionRejectsStaleDraftWithFreshActionKey(t *testing.T) {
	f := admissionFixtureFor(t)
	draft := f.save(t, "stale-input", "第一版", "0")
	f.save(t, draft.ID, "第二版", draft.Revision)
	_, err := f.service.SubmitInput(context.Background(), f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "fresh-stale-action"})
	if !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale revision must conflict: %v", err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_requests`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stale input created %d requests", count)
	}
}
