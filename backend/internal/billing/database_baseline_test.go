package billing_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

// This opt-in measurement is deliberately outside the normal test workload.
// Run only through scripts/measure-billing-database.sh, which delegates database
// creation and deletion to scripts/test-database.sh and never takes a DSN.
func TestDomainSimplificationDatabaseBaseline(t *testing.T) {
	if os.Getenv("BILLING_DATABASE_BASELINE") != "disposable-script" {
		t.Skip("opt-in measurement: run scripts/measure-billing-database.sh")
	}
	output := os.Getenv("BILLING_DATABASE_BASELINE_OUTPUT")
	stage := os.Getenv("BILLING_DATABASE_BASELINE_STAGE")
	if stage == "" {
		stage = "baseline"
	}
	cutoff := map[string]string{"baseline": "0110_billing_repair_native_usage.sql", "indexes": "0111_billing_reverse_indexes.sql", "final": "0112_billing_set_conservation.sql"}[stage]
	if cutoff == "" {
		t.Fatal("stage must be baseline, indexes, or final")
	}
	measurementMigrations := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() > cutoff {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		measurementMigrations[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	if _, exists := measurementMigrations[cutoff]; !exists {
		t.Fatalf("measurement stage %s requires migration %s", stage, cutoff)
	}
	queries := append([]struct{ name, sql string }{}, baselineQueries...)
	if stage == "final" {
		// Explain the actual source-check query from the migrated function.
		raw := string(measurementMigrations[cutoff].Data)
		start := strings.Index(raw, "WITH reservation_totals AS (")
		end := strings.Index(raw, ") INTO source_mismatch;")
		if start < 0 || end < start {
			t.Fatal("cannot locate final conservation query for EXPLAIN")
		}
		query := strings.ReplaceAll(raw[start:end+1], "=wid", "=md5('baseline-workspace')::uuid")
		queries = append(queries, struct{ name, sql string }{"workspace_set_conservation", query})
	}
	if !filepath.IsAbs(output) {
		t.Fatal("an absolute baseline output directory is required")
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for _, lots := range []int{100, 1000, 10000} {
		t.Run(fmt.Sprintf("lots_%d", lots), func(t *testing.T) {
			report := baselineReport{Stage: stage, MigrationCutoff: cutoff, Lots: lots, SeedLedgerRows: 3 * lots, SeedAllocations: lots, SeedPostings: 2 * lots, GoVersion: runtime.Version(), StatementTimeout: "15s", TotalDeadline: "5m"}
			defer func() {
				b, err := json.MarshalIndent(report, "", "  ")
				if err == nil {
					err = os.WriteFile(filepath.Join(output, fmt.Sprintf("lots-%d.json", lots)), append(b, '\n'), 0o644)
				}
				if err != nil {
					t.Error(err)
				}
				if os.Getenv("BILLING_DATABASE_REQUIRE_COMPLETE") == "true" {
					if !report.Validated || len(report.Measurements) != 6 {
						t.Errorf("bounded conservation workload incomplete: validated=%v samples=%d", report.Validated, len(report.Measurements))
					}
					for _, m := range report.Measurements {
						if m.Error != "" {
							t.Errorf("bounded conservation workload failed: rows=%d sample=%d: %s", m.Rows, m.Sample, m.Error)
						}
					}
				}
			}()
			db := baselineDatabase(t)
			// One probe connection and one independent cancellation connection.
			db.SetMaxOpenConns(2)
			if err := database.Migrate(ctx, db, measurementMigrations); err != nil {
				t.Fatal(err)
			}
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if conn != nil {
					_ = conn.Close()
				}
			}()
			if err = conn.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&report.Schema); err != nil || !regexp.MustCompile(`^test_[0-9a-f]{24}$`).MatchString(report.Schema) {
				t.Fatalf("measurement requires testutil's isolated schema: %v", err)
			}
			if err = baselineConfigure(ctx, conn); err != nil {
				t.Fatal(err)
			}
			var backendPID int
			if err = conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&backendPID); err != nil {
				t.Fatal(err)
			}
			report.Environment = baselineJSON(t, ctx, conn, `SELECT json_build_object('version',version(),'fsync',current_setting('fsync'),'synchronous_commit',current_setting('synchronous_commit'),'full_page_writes',current_setting('full_page_writes'),'shared_buffers',current_setting('shared_buffers'),'work_mem',current_setting('work_mem'),'max_locks_per_transaction',current_setting('max_locks_per_transaction'),'track_functions',current_setting('track_functions'),'jit',current_setting('jit'),'migration_count',(SELECT count(*) FROM schema_migrations))`)
			report.Indexes = baselineJSON(t, ctx, conn, `SELECT json_agg(json_build_object('table',tablename,'name',indexname,'definition',indexdef) ORDER BY tablename,indexname) FROM pg_indexes WHERE schemaname=current_schema() AND tablename IN ('billing_ledger','billing_credit_grant_lots','billing_credit_allocations','billing_ledger_allocations')`)
			report.Triggers = baselineTriggerInventory(t, ctx, conn)
			report.ConservationDefinition = baselineJSON(t, ctx, conn, `SELECT to_json(pg_get_functiondef('billing_check_source_conservation()'::regprocedure))`)
			baselineAssertTriggers(t, ctx, conn)
			started := time.Now()
			report.SeedWatchdog, err = baselineSeed(ctx, db, conn, lots)
			report.SeedMS = float64(time.Since(started).Microseconds()) / 1000
			if err != nil {
				report.SeedError = err.Error()
				t.Fatal(err)
			}
			baselineAssertTriggers(t, ctx, conn)
			for _, table := range []string{"billing_ledger", "billing_credit_grant_lots", "billing_reservations", "billing_credit_allocations", "billing_ledger_allocations"} {
				if _, err = conn.ExecContext(ctx, "ANALYZE "+table); err != nil {
					t.Fatal(err)
				}
			}
			// The original, restored deferred trigger must accept the complete
			// fixture before any measured settlement. This is also the warm-up.
			started = time.Now()
			validationCtx, stopValidation := context.WithTimeout(ctx, 15*time.Second)
			finishValidationWatch, err := baselineWatchdog(validationCtx, db, conn)
			if err != nil {
				stopValidation()
				t.Fatal(err)
			}
			_, err = conn.ExecContext(validationCtx, `UPDATE billing_wallets SET available=available WHERE workspace_id=md5('baseline-workspace')::uuid`)
			validationDeadline := validationCtx.Err()
			report.ValidationWatchdog = finishValidationWatch()
			stopValidation()
			if report.ValidationWatchdog.Error != "" {
				t.Fatal(report.ValidationWatchdog.Error)
			}
			report.ValidationMS = float64(time.Since(started).Microseconds()) / 1000
			if err != nil {
				report.ValidationError = err.Error()
				if baselineTimeout(err) || errors.Is(validationDeadline, context.DeadlineExceeded) {
					t.Logf("fixture validation reached bound at %d lots: %v", lots, err)
					conn = baselineReconnect(t, ctx, db, conn, backendPID)
					return
				}
				t.Fatal(err)
			}
			baselineVerifyTotals(t, ctx, conn, lots)
			report.Validated = true
			for _, probe := range queries {
				started = time.Now()
				var plan json.RawMessage
				err = conn.QueryRowContext(ctx, "EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) "+probe.sql).Scan(&plan)
				p := baselinePlan{Name: probe.name, SQL: probe.sql, Plan: plan, WallMS: float64(time.Since(started).Microseconds()) / 1000}
				if err != nil {
					p.Error = err.Error()
					if !baselineTimeout(err) {
						t.Fatal(err)
					}
				}
				report.Plans = append(report.Plans, p)
			}
			for _, rows := range []int{1, 10} {
				for sample := 1; sample <= 3; sample++ {
					if err = conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&backendPID); err != nil {
						t.Fatal(err)
					}
					m := baselineSettle(ctx, db, conn, rows, sample)
					report.Measurements = append(report.Measurements, m)
					if m.Watchdog.Error != "" {
						t.Fatal(m.Watchdog.Error)
					}
					t.Logf("lots=%d rows=%d sample=%d commit_ms=%.3f guard_calls=%d error=%s", lots, rows, sample, m.CommitMS, m.ConservationCalls, m.Error)
					if m.Error != "" {
						if !m.TimedOut {
							t.Fatal(m.Error)
						}
						// A client deadline may close pgx's connection. The next
						// bounded case needs a fresh, fully configured session.
						conn = baselineReconnect(t, ctx, db, conn, backendPID)
						break // Preserve the timed-out attempt; do not repeat it.
					}
					if m.ConservationCalls != int64(1+3*rows) {
						t.Fatalf("unexpected conservation calls: %d, want %d", m.ConservationCalls, 1+3*rows)
					}
				}
			}
			baselineAssertTriggers(t, ctx, conn)
		})
	}
}

type baselineReport struct {
	ConservationDefinition                              json.RawMessage
	Stage, MigrationCutoff                              string
	SeedWatchdog                                        baselineWatchResult
	ValidationWatchdog                                  baselineWatchResult
	Lots, SeedLedgerRows, SeedAllocations, SeedPostings int
	GoVersion, Schema, StatementTimeout, TotalDeadline  string
	Environment, Indexes, Triggers                      json.RawMessage
	SeedMS, ValidationMS                                float64
	SeedError, ValidationError                          string
	Validated                                           bool
	Plans                                               []baselinePlan
	Measurements                                        []baselineMeasurement
}
type baselinePlan struct {
	Name, SQL, Error string
	WallMS           float64
	Plan             json.RawMessage
}
type baselineMeasurement struct {
	Watchdog                                   baselineWatchResult
	Rows, Sample                               int
	LedgerRowsBefore                           int
	WriteMS, CommitMS, TotalMS, ConservationMS float64
	ConservationCalls                          int64
	FunctionStats                              json.RawMessage
	Error                                      string
	TimedOut                                   bool
}

type baselineWatchResult struct {
	Triggered, Cancelled, Terminated bool
	Error                            string
}

var baselineConservationTriggers = []struct{ table, name string }{
	{"billing_wallets", "billing_wallet_conservation"},
	{"billing_credit_grant_lots", "billing_lot_conservation"},
	{"billing_reservations", "billing_reservation_conservation"},
	{"billing_credit_allocations", "billing_allocation_source_check"},
	{"billing_ledger", "billing_event_conservation"},
	{"billing_ledger_allocations", "billing_posting_conservation"},
}

// Only repeated whole-workspace conservation is suspended while bulk-loading
// synthetic history. All FK, CHECK, identity and per-event allocation guards
// remain active. Restoration precedes validation and every measured operation.
func baselineSeed(ctx context.Context, db *sql.DB, conn *sql.Conn, lots int) (watch baselineWatchResult, err error) {
	seedCtx, stopSeed := context.WithTimeout(ctx, 30*time.Second)
	defer stopSeed()
	var pid int
	if err = conn.QueryRowContext(seedCtx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		return watch, err
	}
	finishWatch, err := baselineWatchdog(seedCtx, db, conn)
	if err != nil {
		return watch, err
	}
	disabled := 0
	defer func() {
		watch = finishWatch()
		if watch.Error != "" {
			err = errors.Join(err, errors.New(watch.Error))
		}
		restoreCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		control, controlErr := db.Conn(restoreCtx)
		if controlErr != nil {
			err = errors.Join(err, controlErr)
			return
		}
		defer control.Close()
		if err != nil {
			_, stopErr := control.ExecContext(restoreCtx, `SELECT pg_terminate_backend(pid,3000) FROM pg_stat_activity WHERE pid=$1 AND pid<>pg_backend_pid() AND application_name='billing-baseline:'||current_schema() AND datname=current_database()`, pid)
			err = errors.Join(err, stopErr)
		}
		for _, trigger := range baselineConservationTriggers[:disabled] {
			_, restoreErr := control.ExecContext(restoreCtx, "ALTER TABLE "+trigger.table+" ENABLE TRIGGER "+trigger.name)
			err = errors.Join(err, restoreErr)
		}
	}()
	for _, trigger := range baselineConservationTriggers {
		if _, err = conn.ExecContext(seedCtx, "ALTER TABLE "+trigger.table+" DISABLE TRIGGER "+trigger.name); err != nil {
			return watch, err
		}
		disabled++
	}
	tx, err := conn.BeginTx(seedCtx, nil)
	if err != nil {
		return watch, err
	}
	defer tx.Rollback()
	for _, query := range baselineSeedStatements {
		if _, err = tx.ExecContext(seedCtx, query, lots); err != nil {
			return watch, err
		}
	}
	err = tx.Commit()
	return watch, err
}

var baselineSeedStatements = []string{
	`INSERT INTO workspaces(id,name) SELECT md5('baseline-workspace')::uuid,'Synthetic baseline' WHERE $1::int>0`,
	`INSERT INTO billing_wallets(id,workspace_id,available,reserved) VALUES(md5('baseline-wallet')::uuid,md5('baseline-workspace')::uuid,50*$1::bigint,40*$1::bigint)`,
	`INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) SELECT md5('baseline-group')::uuid,md5('baseline-workspace')::uuid,billing_current_transaction_ref() WHERE $1::int>0`,
	`INSERT INTO billing_units(id,workspace_id,business_key) SELECT md5('unit-'||n)::uuid,md5('baseline-workspace')::uuid,'unit-'||n FROM generate_series(1,$1::int) n`,
	`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) SELECT md5('lot-'||n)::uuid,md5('baseline-workspace')::uuid,'grant','lot-'||n,100,50 FROM generate_series(1,$1::int) n`,
	`INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount,billing_unit_id) SELECT md5('reservation-'||n)::uuid,md5('baseline-workspace')::uuid,'reservation-'||n,'generation',50,md5('unit-'||n)::uuid FROM generate_series(1,$1::int) n`,
	`INSERT INTO billing_credit_allocations(id,workspace_id,grant_lot_id,reservation_id,amount,settled_amount,status) SELECT md5('allocation-'||n)::uuid,md5('baseline-workspace')::uuid,md5('lot-'||n)::uuid,md5('reservation-'||n)::uuid,50,10,'partially_settled' FROM generate_series(1,$1::int) n`,
	`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,billing_unit_id,reservation_id,grant_lot_id)
 SELECT md5(k||'-'||n)::uuid,md5('baseline-workspace')::uuid,k||'-'||n,k,a,d,r,md5('baseline-group')::uuid,
 CASE WHEN k<>'grant' THEN md5('unit-'||n)::uuid END,CASE WHEN k<>'grant' THEN md5('reservation-'||n)::uuid END,CASE WHEN k='grant' THEN md5('lot-'||n)::uuid END
 FROM generate_series(1,$1::int) n CROSS JOIN (VALUES('grant',100,100,0),('generation_reserve',50,-50,50),('generation_settle',10,0,-10)) x(k,a,d,r)`,
	`INSERT INTO billing_ledger_allocations(ledger_id,workspace_id,reservation_id,allocation_id,amount)
 SELECT md5(k||'-'||n)::uuid,md5('baseline-workspace')::uuid,md5('reservation-'||n)::uuid,md5('allocation-'||n)::uuid,a
 FROM generate_series(1,$1::int) n CROSS JOIN (VALUES('generation_reserve',50),('generation_settle',10)) x(k,a)`,
}

func baselineSettle(ctx context.Context, db *sql.DB, conn *sql.Conn, rows, sample int) (m baselineMeasurement) {
	m.Rows, m.Sample = rows, sample
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM billing_ledger`).Scan(&m.LedgerRowsBefore); err != nil {
		m.Error = err.Error()
		return m
	}
	startCalls, startMS, _, err := baselineFunctionStats(ctx, conn)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	transactionCtx, stopTransaction := context.WithTimeout(ctx, 15*time.Second)
	defer stopTransaction()
	finishWatch, err := baselineWatchdog(transactionCtx, db, conn)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	watchFinished := false
	defer func() {
		if !watchFinished {
			m.Watchdog = finishWatch()
		}
	}()
	started := time.Now()
	tx, err := conn.BeginTx(transactionCtx, nil)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	defer tx.Rollback()
	key := fmt.Sprintf("measure-%d-%d", rows, sample)
	queries := []string{
		`INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) VALUES(md5($1)::uuid,md5('baseline-workspace')::uuid,billing_current_transaction_ref())`,
		`UPDATE billing_credit_allocations SET settled_amount=settled_amount+1 WHERE id IN (SELECT md5('allocation-'||n)::uuid FROM generate_series(1,$2::int) n) AND $1::text<>''`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,billing_unit_id,reservation_id)
 SELECT md5($1||'-'||n)::uuid,md5('baseline-workspace')::uuid,$1||'-'||n,'generation_settle',1,0,-1,md5($1)::uuid,md5('unit-'||n)::uuid,md5('reservation-'||n)::uuid FROM generate_series(1,$2::int) n`,
		`INSERT INTO billing_ledger_allocations(ledger_id,workspace_id,reservation_id,allocation_id,amount)
 SELECT md5($1||'-'||n)::uuid,md5('baseline-workspace')::uuid,md5('reservation-'||n)::uuid,md5('allocation-'||n)::uuid,1 FROM generate_series(1,$2::int) n`,
		`UPDATE billing_wallets SET reserved=reserved-$2::int WHERE workspace_id=md5('baseline-workspace')::uuid AND $1::text<>''`,
	}
	for i, query := range queries {
		args := []any{key, rows}
		if i == 0 {
			args = args[:1]
		}
		if _, err = tx.ExecContext(transactionCtx, query, args...); err != nil {
			break
		}
	}
	m.WriteMS = float64(time.Since(started).Microseconds()) / 1000
	if err == nil {
		commitStart := time.Now()
		err = tx.Commit()
		m.CommitMS = float64(time.Since(commitStart).Microseconds()) / 1000
	} else {
		_ = tx.Rollback()
	}
	m.TotalMS = float64(time.Since(started).Microseconds()) / 1000
	if err != nil {
		m.Error, m.TimedOut = err.Error(), baselineTimeout(err) || errors.Is(transactionCtx.Err(), context.DeadlineExceeded)
	}
	m.Watchdog = finishWatch()
	watchFinished = true
	calls, totalMS, stats, statsErr := baselineFunctionStats(ctx, conn)
	if statsErr != nil {
		m.Error = errors.Join(err, statsErr).Error()
		m.ConservationCalls, m.ConservationMS = -1, -1
	} else {
		m.ConservationCalls, m.ConservationMS, m.FunctionStats = calls-startCalls, totalMS-startMS, stats
	}
	return m
}

func baselineDatabase(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL not set; run scripts/test-database.sh")
	}
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid disposable test database URL")
	}
	// Also bound the admin connection owned by testutil: its DROP SCHEMA must
	// not wait without a deadline if a failed probe still owns relation locks.
	q := u.Query()
	q.Set("statement_timeout", "15000")
	q.Set("lock_timeout", "3000")
	u.RawQuery = q.Encode()
	t.Setenv("TEST_DATABASE_URL", u.String())
	db := testutil.Database(t)
	db.SetMaxOpenConns(2)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		var stopped bool
		err := db.QueryRowContext(cleanupCtx, `SELECT COALESCE(bool_and(pg_terminate_backend(pid,3000)),true) FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND application_name='billing-baseline:'||current_schema() AND datname=current_database() AND state<>'idle'`).Scan(&stopped)
		if err != nil || !stopped {
			t.Errorf("probe backend cleanup: stopped=%v error=%v", stopped, err)
		}
	})
	return db
}

// The watchdog must interrupt deferred COMMIT work independently of the driver
// context, while refusing a connection without this random schema's probe tag.
// These small real-PostgreSQL checks also run in the normal database gate.
func TestDatabaseBaselineWatchdogRequiresExactProbeIdentity(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		t.Run(fmt.Sprintf("mismatched_identity_%v", mismatch), func(t *testing.T) {
			db := baselineDatabase(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err = baselineConfigure(ctx, conn); err != nil {
				t.Fatal(err)
			}
			if mismatch {
				if _, err = conn.ExecContext(ctx, `SET application_name='unrelated-synthetic-session'`); err != nil {
					t.Fatal(err)
				}
			} else {
				_, err = conn.ExecContext(ctx, `CREATE TABLE baseline_slow_commit(id int PRIMARY KEY);
 CREATE FUNCTION baseline_slow_commit_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(5); RETURN NULL; END $$;
 CREATE CONSTRAINT TRIGGER baseline_slow_commit AFTER INSERT ON baseline_slow_commit DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION baseline_slow_commit_guard()`)
				if err != nil {
					t.Fatal(err)
				}
			}
			watchCtx, stopWatch := context.WithTimeout(ctx, 500*time.Millisecond)
			finish, err := baselineWatchdog(watchCtx, db, conn)
			if err != nil {
				stopWatch()
				t.Fatal(err)
			}
			if mismatch {
				_, err = conn.ExecContext(ctx, `SELECT pg_sleep(1)`)
			} else {
				var tx *sql.Tx
				tx, err = conn.BeginTx(ctx, nil)
				if err == nil {
					_, err = tx.ExecContext(ctx, `INSERT INTO baseline_slow_commit VALUES(1)`)
					if err == nil {
						err = tx.Commit()
					}
					_ = tx.Rollback()
				}
			}
			result := finish()
			stopWatch()
			if result.Error != "" || !result.Triggered || result.Cancelled == mismatch {
				t.Fatalf("incorrect watchdog result: %+v, operation=%v", result, err)
			}
			if mismatch && err != nil {
				t.Fatalf("unmatched session was interrupted: %v", err)
			}
			if !mismatch && !baselineTimeout(err) {
				t.Fatalf("deferred COMMIT was not cancelled: %v", err)
			}
		})
	}
}

func baselineConfigure(ctx context.Context, conn *sql.Conn) error {
	for _, setting := range []string{`SELECT set_config('application_name','billing-baseline:'||current_schema(),false)`, `SET statement_timeout='15s'`, `SET lock_timeout='3s'`, `SET track_functions='pl'`, `SET stats_fetch_consistency='none'`} {
		if _, err := conn.ExecContext(ctx, setting); err != nil {
			return err
		}
	}
	return nil
}

// Cancellation uses a different connection so an in-flight COMMIT cannot hold
// its cancellation behind database/sql's connection lock. PID, database and
// the exact random-schema application name must all match before any signal.
func baselineWatchdog(ctx context.Context, db *sql.DB, conn *sql.Conn) (func() baselineWatchResult, error) {
	var pid int
	if err := conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	finished := make(chan baselineWatchResult, 1)
	go func() {
		var result baselineWatchResult
		defer func() { finished <- result }()
		select {
		case <-done:
			return
		case <-ctx.Done():
			result.Triggered = true
		}
		controlCtx, stopControl := context.WithTimeout(context.Background(), 8*time.Second)
		defer stopControl()
		err := db.QueryRowContext(controlCtx, `SELECT COALESCE(bool_or(pg_cancel_backend(pid)),false) FROM pg_stat_activity WHERE pid=$1 AND pid<>pg_backend_pid() AND application_name='billing-baseline:'||current_schema() AND datname=current_database()`, pid).Scan(&result.Cancelled)
		if err != nil {
			result.Error = err.Error()
			return
		}
		if !result.Cancelled {
			return
		}
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-controlCtx.Done():
			result.Error = controlCtx.Err().Error()
			return
		case <-timer.C:
		}
		err = db.QueryRowContext(controlCtx, `SELECT COALESCE(bool_or(pg_terminate_backend(pid,3000)),false) FROM pg_stat_activity WHERE pid=$1 AND pid<>pg_backend_pid() AND application_name='billing-baseline:'||current_schema() AND datname=current_database() AND state<>'idle'`, pid).Scan(&result.Terminated)
		if err != nil {
			result.Error = err.Error()
		}
	}()
	return func() baselineWatchResult {
		close(done)
		return <-finished
	}, nil
}

func baselineReconnect(t *testing.T, ctx context.Context, db *sql.DB, previous *sql.Conn, pid int) *sql.Conn {
	t.Helper()
	_ = previous.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = baselineConfigure(ctx, conn); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	// A timed-out COMMIT has an unknown outcome. Stop only this probe's old
	// backend, if it still exists, so schema cleanup cannot wait on its work.
	// This runs solely in the script-owned disposable PostgreSQL container.
	_, err = conn.ExecContext(ctx, `SELECT pg_terminate_backend(pid,5000) FROM pg_stat_activity WHERE pid=$1 AND pid<>pg_backend_pid() AND application_name='billing-baseline:'||current_schema() AND datname=current_database()`, pid)
	if err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	return conn
}

func baselineFunctionStats(ctx context.Context, conn *sql.Conn) (int64, float64, json.RawMessage, error) {
	// Force this dedicated backend's counters out after COMMIT, then read a
	// fresh statistics snapshot. Deferred work is included in the actual commit.
	if _, err := conn.ExecContext(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
		return 0, 0, nil, err
	}
	var calls int64
	var total float64
	err := conn.QueryRowContext(ctx, `SELECT COALESCE(sum(calls),0),COALESCE(sum(total_time),0) FROM pg_stat_user_functions WHERE schemaname=current_schema() AND funcname='billing_check_source_conservation'`).Scan(&calls, &total)
	var stats json.RawMessage
	if err == nil {
		err = conn.QueryRowContext(ctx, `SELECT COALESCE(json_agg(json_build_object('function',funcname,'calls',calls,'total_ms',total_time,'self_ms',self_time) ORDER BY funcname),'[]') FROM pg_stat_user_functions WHERE schemaname=current_schema()`).Scan(&stats)
	}
	return calls, total, stats, err
}

func baselineVerifyTotals(t *testing.T, ctx context.Context, conn *sql.Conn, lots int) {
	t.Helper()
	var valid bool
	err := conn.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM billing_ledger)=$1::bigint*3 AND
 (SELECT count(*) FROM billing_credit_grant_lots)=$1 AND
 (SELECT count(*) FROM billing_credit_allocations)=$1 AND
 (SELECT count(*) FROM billing_ledger_allocations)=$1::bigint*2 AND
 (SELECT available=$1::bigint*50 AND reserved=$1::bigint*40 AND refund_reserved=0 FROM billing_wallets) AND
 (SELECT sum(available_delta)=$1::bigint*50 AND sum(reserved_delta)=$1::bigint*40 FROM billing_ledger) AND
 (SELECT sum(available_amount)=$1::bigint*50 FROM billing_credit_grant_lots) AND
 (SELECT sum(amount-settled_amount-released_amount)=$1::bigint*40 FROM billing_credit_allocations)`, lots).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("synthetic history totals invalid: %v, %v", valid, err)
	}
}

func baselineAssertTriggers(t *testing.T, ctx context.Context, conn *sql.Conn) {
	t.Helper()
	var active, inactive int
	err := conn.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE t.tgenabled='O'),count(*) FILTER(WHERE t.tgenabled<>'O') FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_proc p ON p.oid=t.tgfoid WHERE n.nspname=current_schema() AND p.proname='billing_check_source_conservation'`).Scan(&active, &inactive)
	if err != nil || active != 6 || inactive != 0 {
		t.Fatalf("original conservation triggers not restored: active=%d inactive=%d error=%v", active, inactive, err)
	}
}

func baselineTriggerInventory(t *testing.T, ctx context.Context, conn *sql.Conn) json.RawMessage {
	return baselineJSON(t, ctx, conn, `SELECT json_agg(json_build_object('table',c.relname,'name',t.tgname,'enabled',t.tgenabled,'definition',pg_get_triggerdef(t.oid)) ORDER BY c.relname,t.tgname) FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND c.relname LIKE 'billing_%' AND NOT t.tgisinternal`)
}
func baselineJSON(t *testing.T, ctx context.Context, conn *sql.Conn, query string) json.RawMessage {
	t.Helper()
	var out json.RawMessage
	if err := conn.QueryRowContext(ctx, query).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
func baselineTimeout(err error) bool {
	var pg *pgconn.PgError
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &pg) && (pg.Code == "57014" || pg.Code == "55P03"))
}

var baselineQueries = []struct{ name, sql string }{
	{"grant_lot_ledger", `SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE grant_lot_id=md5('lot-50')::uuid AND kind IN ('grant','generation_refund') AND reservation_id IS NULL`},
	{"allocation_postings", `SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=md5('allocation-50')::uuid AND l.kind IN ('generation_settle','refund_commit')`},
	{"workspace_lot_conservation", `SELECT EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=md5('baseline-workspace')::uuid AND g.amount<>g.available_amount+(SELECT COALESCE(sum(amount-released_amount-returned_amount),0) FROM billing_credit_allocations WHERE grant_lot_id=g.id)+(SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE grant_lot_id=g.id AND kind='adjustment_debit'))`},
	{"workspace_posting_conservation", `SELECT EXISTS(SELECT 1 FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id WHERE a.workspace_id=md5('baseline-workspace')::uuid AND a.settled_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_settle','refund_commit')))`},
}
