package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type m1ImageObservationValidator struct {
	before func()
	inner  filevault.Validator
}

func (v m1ImageObservationValidator) Validate(ctx context.Context, path, mime string) (filevault.Media, error) {
	v.before()
	return v.inner.Validate(ctx, path, mime)
}

// A successful native response precedes local validation; neither that fact nor
// an elapsed local validation may authorize publishing an invalid file.
func TestM1ImageTerminalObservationPrecedesLocalValidation(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated image validator required")
	}
	for _, mode := range []string{"slow_validation", "invalid_image", "observation_failure", "retrieval_failure"} {
		t.Run(mode, func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			cfg.Controls.ExternalWait = 3 * time.Second
			cfg.Controls.RiskWait = 4 * time.Second
			cfg.ScriptTimeout, cfg.ImageTimeout, cfg.VideoWait = time.Second, time.Second, time.Second
			preview := m1PreviewClient(t)
			gets, validations := 0, 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					gets++
					if mode == "retrieval_failure" {
						return nil, io.ErrUnexpectedEOF
					}
					if mode == "invalid_image" {
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/png"}}, Body: io.NopCloser(strings.NewReader("invalid image bytes"))}, nil
					}
				}
				return preview.Transport.RoundTrip(r)
			})}
			cfg.Validator = m1ImageObservationValidator{inner: filevault.DockerValidator{Image: image}, before: func() {
				validations++
				var native string
				var published int
				if err := f.db.QueryRow(`SELECT (SELECT o.state FROM ai_submission_observations o JOIN ai_attempts a ON a.id=o.attempt_id WHERE a.capability_code='image.generate' ORDER BY o.sequence DESC LIMIT 1),(SELECT count(*) FROM creation_stage_publications p JOIN creation_stage_outputs o ON o.id=p.output_id WHERE o.kind='keyframe')`).Scan(&native, &published); err != nil || native != "succeeded" || published != 0 {
					t.Error("native success must persist before local validation without publishing", native, published, err)
				}
				if mode == "slow_validation" {
					// Cross the original risk deadline, then run the real decoder.
					time.Sleep(4100 * time.Millisecond)
				}
			}}
			g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
			if err != nil {
				t.Fatal(err)
			}
			backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
			runM1Stage(t, backend, g.handlers(), "stage_start")
			if err = g.reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			var chargesBefore int
			if err = f.db.QueryRow(`SELECT count(*) FROM billing_ledger WHERE kind='generation_settle'`).Scan(&chargesBefore); err != nil {
				t.Fatal(err)
			}
			if mode == "observation_failure" {
				if _, err = f.db.Exec(`CREATE FUNCTION reject_image_success() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN IF NEW.state='succeeded' THEN RAISE EXCEPTION 'SYNTHETIC_IMAGE_OBSERVATION'; END IF; RETURN NEW; END$$; CREATE TRIGGER reject_image_success BEFORE INSERT ON ai_submission_observations FOR EACH ROW EXECUTE FUNCTION reject_image_success()`); err != nil {
					t.Fatal(err)
				}
			}
			job, found, err := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "keyframe"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal("keyframe claim", found, err)
			}
			input, err := backend.Load(context.Background(), job)
			if err != nil {
				t.Fatal(err)
			}
			result, err := g.keyframe(context.Background(), input)
			if mode == "slow_validation" {
				if err != nil || result.Deferral != nil || result.Status != "succeeded" {
					t.Fatal("local validation misclassified a timely native success", result.Status, result.Deferral, err)
				}
				if err = backend.Complete(context.Background(), job, kernel.NewID(), result); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || result.Publish != nil {
				t.Fatal("invalid or unrecorded native result acquired publication", err)
			}
			if mode == "retrieval_failure" && (!errors.Is(err, ai.ErrUnavailable) || result.Deferral != nil || gets != 1 || validations != 0) {
				t.Fatal("retrieval failure was hidden as a control wait", result.Deferral, gets, validations, err)
			}
			var outputs, publications, closures, ready, results, charges int
			if err = f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_stage_outputs WHERE kind='keyframe'),(SELECT count(*) FROM creation_stage_publications p JOIN creation_stage_outputs o ON o.id=p.output_id WHERE o.kind='keyframe'),(SELECT count(*) FROM ai_execution_control_events WHERE kind IN ('business_timeout','risk_closed')),(SELECT count(*) FROM file_versions WHERE state='ready'),(SELECT count(*) FROM workflow_job_results r JOIN workflow_jobs j ON j.id=r.job_id WHERE j.kind='keyframe'),(SELECT count(*) FROM billing_ledger WHERE kind='generation_settle')`).Scan(&outputs, &publications, &closures, &ready, &results, &charges); err != nil {
				t.Fatal(err)
			}
			if mode == "slow_validation" {
				if outputs != 1 || publications != 1 || closures != 0 || gets != 1 || validations != 1 {
					t.Fatal("timely native success lost exact validated publication", outputs, publications, closures, gets, validations)
				}
			} else {
				if publications != 0 || ready != 0 || results != 0 || charges != chargesBefore {
					t.Fatal("failed gate published or charged", publications, ready, results, charges)
				}
				if outputs != 0 || (mode == "observation_failure" && (gets != 0 || validations != 0)) {
					t.Fatal("failed gate retained output or continued retrieval", outputs, gets, validations)
				}
			}
		})
	}
}
