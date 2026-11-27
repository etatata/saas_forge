package testutil_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"testing"
	"time"

	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

type cloneProbeSample struct {
	Round          int     `json:"round"`
	Mode           string  `json:"mode"`
	PrepareSeconds float64 `json:"prepareSeconds"`
	VerifySeconds  float64 `json:"verifySeconds"`
	CleanupSeconds float64 `json:"cleanupSeconds"`
	Passed         bool    `json:"passed"`
	Error          string  `json:"error,omitempty"`
}

type cloneProbeReport struct {
	StartedAt             time.Time          `json:"startedAt"`
	FinishedAt            time.Time          `json:"finishedAt"`
	GoVersion             string             `json:"goVersion"`
	PostgresVersion       string             `json:"postgresVersion"`
	Settings              map[string]string  `json:"settings"`
	Migrations            map[string]string  `json:"migrations"`
	MigrationDigest       string             `json:"migrationDigest"`
	StructureDigest       string             `json:"structureDigest"`
	StructureCounts       map[string]int     `json:"structureCounts"`
	TemplateSetupSeconds  float64            `json:"templateSetupSeconds"`
	IsolationSetupSeconds float64            `json:"isolationSetupSeconds"`
	FinalCleanupSeconds   float64            `json:"finalCleanupSeconds"`
	Samples               []cloneProbeSample `json:"samples"`
	CleanupVerified       bool               `json:"cleanupVerified"`
	Passed                bool               `json:"passed"`
	Error                 string             `json:"error,omitempty"`
}

// Explicit experiment only: the ordinary gate continues to use Database().
func TestDatabaseCloneProbe(t *testing.T) {
	if os.Getenv("TEST_DATABASE_CLONE_PROBE") != "disposable-script" {
		t.Skip("opt-in measurement: run scripts/measure-test-database.sh")
	}
	dsn, err := cloneProbeTarget(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("TEST_DATABASE_CLONE_OUTPUT")
	if !filepath.IsAbs(dir) {
		t.Fatal("absolute measurement output required")
	}
	out, err := os.OpenFile(filepath.Join(dir, "clone-probe.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal("new evidence file required")
	}
	report := cloneProbeReport{StartedAt: time.Now().UTC(), GoVersion: runtime.Version()}
	err = runCloneProbe(dsn, &report)
	report.FinishedAt = time.Now().UTC()
	report.Passed = err == nil
	if err != nil {
		report.Error = err.Error()
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	writeErr := encoder.Encode(report)
	closeErr := out.Close()
	if err != nil {
		t.Error(err)
	}
	if writeErr != nil || closeErr != nil {
		t.Fatal("measurement evidence write failed", writeErr, closeErr)
	}
}

func cloneProbeTarget(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return nil, errors.New("requires the disposable script database")
	}
	password, hasPassword := u.User.Password()
	port, portErr := strconv.Atoi(u.Port())
	if u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || portErr != nil || port < 1 || port > 65535 || u.Path != "/saasforge" || u.User.Username() != "saasforge" || !hasPassword || password != "local-test-only" || u.RawQuery != "sslmode=disable" || u.Fragment != "" {
		return nil, errors.New("requires the disposable script database")
	}
	return u, nil
}

func runCloneProbe(dsn *url.URL, report *cloneProbeReport) (result error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", dsn.String())
	if err != nil {
		return err
	}
	defer admin.Close()
	admin.SetMaxOpenConns(1)
	if err = admin.PingContext(ctx); err != nil {
		return err
	}
	report.Settings = map[string]string{}
	for _, setting := range []string{"server_version", "fsync", "synchronous_commit", "full_page_writes", "max_locks_per_transaction", "max_wal_size", "min_wal_size", "checkpoint_timeout"} {
		var value string
		if err = admin.QueryRowContext(ctx, "SELECT current_setting($1)", setting).Scan(&value); err != nil {
			return err
		}
		report.Settings[setting] = value
	}
	report.PostgresVersion = report.Settings["server_version"]
	for _, setting := range []string{"fsync", "synchronous_commit", "full_page_writes"} {
		if report.Settings[setting] != "on" {
			return fmt.Errorf("probe requires %s=on", setting)
		}
	}
	report.Migrations, err = cloneProbeMigrationHashes()
	if err != nil {
		return err
	}
	report.MigrationDigest = cloneProbeDigest(report.Migrations)
	var random [12]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	prefix := "clone_probe_" + hex.EncodeToString(random[:])
	owned := map[string]bool{}
	baselineSchemaOwned := false
	cleanupBaseline := func(ctx context.Context) error {
		if !baselineSchemaOwned {
			return nil
		}
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA clone_probe CASCADE"); err != nil {
			return err
		}
		baselineSchemaOwned = false
		return nil
	}
	defer func() {
		start := time.Now()
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		result = errors.Join(result, cleanupBaseline(cleanupCtx))
		for name := range owned {
			if err := cloneProbeDrop(cleanupCtx, admin, owned, name); err != nil {
				result = errors.Join(result, err)
			}
		}
		report.FinalCleanupSeconds = time.Since(start).Seconds()
		report.CleanupVerified = len(owned) == 0 && !baselineSchemaOwned
	}()
	create := func(name, template string) (*sql.DB, error) {
		if !regexp.MustCompile(`^clone_probe_[0-9a-f]{24}_(template|isolation|r[1-3]_(baseline|clone))$`).MatchString(name) {
			return nil, errors.New("invalid owned database name")
		}
		if template != "template0" && !owned[template] {
			return nil, errors.New("unowned template")
		}
		if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`" TEMPLATE "`+template+`"`); err != nil {
			return nil, err
		}
		owned[name] = true
		return cloneProbeOpen(dsn, name)
	}
	start := time.Now()
	template := prefix + "_template"
	templateDB, err := create(template, "template0")
	if err != nil {
		return err
	}
	defer templateDB.Close()
	if err = cloneProbeMigrate(ctx, templateDB); err != nil {
		return err
	}
	want, err := cloneProbeStructure(ctx, templateDB)
	if err != nil {
		return err
	}
	if err = cloneProbeLedger(ctx, templateDB, report.Migrations); err != nil {
		return err
	}
	report.StructureDigest = cloneProbeDigest(want)
	report.StructureCounts = map[string]int{}
	for key, values := range want {
		report.StructureCounts[key] = len(values)
	}
	if err = templateDB.Close(); err != nil {
		return err
	}
	// No connection can mutate or hold the completed template while it is cloned.
	if _, err = admin.ExecContext(ctx, `ALTER DATABASE "`+template+`" ALLOW_CONNECTIONS false`); err != nil {
		return err
	}
	report.TemplateSetupSeconds = time.Since(start).Seconds()
	start = time.Now()
	isolationDB, err := create(prefix+"_isolation", template)
	if err != nil {
		return err
	}
	defer isolationDB.Close()
	if err = cloneProbeTransactions(ctx, isolationDB, "isolation"); err != nil {
		return err
	}
	report.IsolationSetupSeconds = time.Since(start).Seconds()
	for round := 1; round <= 3; round++ {
		modes := []string{"baseline", "clone"}
		if round%2 == 0 {
			modes = []string{"clone", "baseline"}
		}
		for _, mode := range modes {
			sample := cloneProbeSample{Round: round, Mode: mode}
			name := fmt.Sprintf("%s_r%d_%s", prefix, round, mode)
			start = time.Now()
			var db *sql.DB
			var sampleErr error
			if mode == "baseline" {
				// Match the existing fixture: new schema in the disposable
				// shared database, then the complete explicit migration path.
				db, sampleErr = cloneProbeOpen(dsn, "saasforge")
				if sampleErr == nil {
					_, sampleErr = db.ExecContext(ctx, "CREATE SCHEMA clone_probe")
					baselineSchemaOwned = sampleErr == nil
				}
				if sampleErr == nil {
					sampleErr = database.Migrate(ctx, db, migrations.Files)
				}
			} else {
				db, sampleErr = create(name, template)
			}
			// Both preparation paths include establishing their usable connection.
			if sampleErr == nil {
				sampleErr = db.PingContext(ctx)
			}
			sample.PrepareSeconds = time.Since(start).Seconds()
			start = time.Now()
			if sampleErr == nil {
				got, e := cloneProbeStructure(ctx, db)
				sampleErr = e
				if e == nil && !reflect.DeepEqual(want, got) {
					sampleErr = errors.New("schema structure differs from migrated template")
				}
			}
			if sampleErr == nil {
				sampleErr = cloneProbeLedger(ctx, db, report.Migrations)
			}
			if sampleErr == nil {
				sampleErr = cloneProbeTransactions(ctx, db, mode)
			}
			if sampleErr == nil {
				var count int
				sampleErr = isolationDB.QueryRowContext(ctx, "SELECT count(*) FROM clone_probe_observations WHERE value='isolation'").Scan(&count)
				if sampleErr == nil && count != 1 {
					sampleErr = errors.New("sample changed independent clone")
				}
			}
			sample.VerifySeconds = time.Since(start).Seconds()
			start = time.Now()
			if db != nil {
				sampleErr = errors.Join(sampleErr, db.Close())
			}
			cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
			if mode == "baseline" {
				sampleErr = errors.Join(sampleErr, cleanupBaseline(cleanupCtx))
			}
			if owned[name] {
				sampleErr = errors.Join(sampleErr, cloneProbeDrop(cleanupCtx, admin, owned, name))
			}
			stop()
			sample.CleanupSeconds = time.Since(start).Seconds()
			sample.Passed = sampleErr == nil
			if sampleErr != nil {
				sample.Error = sampleErr.Error()
			}
			report.Samples = append(report.Samples, sample)
			if sampleErr != nil {
				return sampleErr
			}
		}
	}
	return nil
}

func cloneProbeOpen(dsn *url.URL, name string) (*sql.DB, error) {
	u := *dsn
	u.Path = "/" + name
	q := u.Query()
	q.Set("search_path", "clone_probe")
	q.Set("statement_timeout", "20000")
	q.Set("lock_timeout", "5000")
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err == nil {
		db.SetMaxOpenConns(2)
	}
	return db, err
}

func cloneProbeDrop(ctx context.Context, db *sql.DB, owned map[string]bool, name string) error {
	if !owned[name] {
		return errors.New("refusing to drop unowned database")
	}
	if _, err := db.ExecContext(ctx, `DROP DATABASE "`+name+`" WITH (FORCE)`); err != nil {
		return err
	}
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return errors.New("owned database cleanup unverified")
	}
	delete(owned, name)
	return nil
}

func cloneProbeMigrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA clone_probe"); err != nil {
		return err
	}
	return database.Migrate(ctx, db, migrations.Files)
}

func cloneProbeMigrationHashes() (map[string]string, error) {
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, entry := range entries {
		data, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(data)
		out[entry.Name()] = hex.EncodeToString(hash[:])
	}
	return out, nil
}

func cloneProbeDigest(value any) string {
	data, _ := json.Marshal(value)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func cloneProbeLedger(ctx context.Context, db *sql.DB, want map[string]string) error {
	rows, err := db.QueryContext(ctx, "SELECT version,checksum FROM schema_migrations")
	if err != nil {
		return err
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, hash string
		if err := rows.Scan(&name, &hash); err != nil {
			return err
		}
		got[name] = hash
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !reflect.DeepEqual(want, got) {
		return errors.New("migration ledger mismatch")
	}
	return nil
}

func cloneProbeTransactions(ctx context.Context, db *sql.DB, value string) error {
	// An auxiliary object exercises real transaction visibility without inventing
	// or bypassing business facts. Its absence also proves clone independence.
	if _, err := db.ExecContext(ctx, "CREATE TABLE clone_probe_observations(id integer PRIMARY KEY,value text NOT NULL)"); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO clone_probe_observations VALUES(1,$1)", value); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx2.Rollback()
	if _, err = tx2.ExecContext(ctx, "INSERT INTO clone_probe_observations VALUES(2,'rollback')"); err != nil {
		return err
	}
	if err = tx2.Rollback(); err != nil {
		return err
	}
	var count, matched int
	if err = db.QueryRowContext(ctx, "SELECT count(*),count(*) FILTER (WHERE id=1 AND value=$1) FROM clone_probe_observations", value).Scan(&count, &matched); err != nil {
		return err
	}
	if count != 1 || matched != 1 {
		return errors.New("commit/rollback visibility mismatch")
	}
	return nil
}

func cloneProbeStructure(ctx context.Context, db *sql.DB) (map[string][]string, error) {
	queries := map[string]string{
		"relations":   `SELECT jsonb_build_array(c.relname,c.relkind,c.relpersistence,c.relrowsecurity,c.relforcerowsecurity,c.reloptions,c.relacl)::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema()`,
		"columns":     `SELECT jsonb_build_array(c.relname,a.attname,a.attnum,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,pg_get_expr(d.adbin,d.adrelid))::text FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE n.nspname=current_schema() AND a.attnum>0 AND NOT a.attisdropped`,
		"constraints": `SELECT jsonb_build_array(c.relname,k.conname,k.contype,k.condeferrable,k.condeferred,k.convalidated,pg_get_constraintdef(k.oid,true))::text FROM pg_constraint k JOIN pg_class c ON c.oid=k.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema()`,
		"indexes":     `SELECT jsonb_build_array(c.relname,i.indisvalid,i.indisready,pg_get_indexdef(i.indexrelid))::text FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema()`,
		"functions":   `SELECT jsonb_build_array(p.proname,p.prokind,p.proconfig,p.proacl,pg_get_functiondef(p.oid))::text FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=current_schema() AND p.prokind<>'a'`,
		"triggers":    `SELECT jsonb_build_array(c.relname,t.tgenabled,pg_get_triggerdef(t.oid,true))::text FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND NOT t.tgisinternal`,
		"views":       `SELECT jsonb_build_array(c.relname,pg_get_viewdef(c.oid,true))::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND c.relkind IN ('v','m')`,
	}
	out := map[string][]string{}
	for key, query := range queries {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		values := []string{}
		for rows.Next() {
			var value string
			if err = rows.Scan(&value); err != nil {
				rows.Close()
				return nil, err
			}
			values = append(values, value)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		sort.Strings(values)
		out[key] = values
	}
	return out, nil
}
