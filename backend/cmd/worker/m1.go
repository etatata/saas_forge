package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/telemetry"
)

// This private, explicit profile bounds one task. Credentials and encryption
// keys are supplied independently through the process environment.
type m1Profile struct {
	Controls                                                                                       *m1ControlProfile
	WorkspaceID, TaskID, ObjectDirectory, MediaImage, CompositionDirectory                         string
	Models                                                                                         map[string]application.M1ModelLimit
	Budget                                                                                         ai.ExecutionBudgetPolicy
	DatabaseTimeout, ScriptTimeout, ImageTimeout, VideoWait, VideoPollInterval, CompositionTimeout string
	CaptureKeyID                                                                                   string
}

type m1ControlProfile = application.M1ExecutionControlProfile

func (p m1Profile) executionControls() (*ai.ExecutionControlPolicy, error) {
	return p.Controls.Policy()
}

func configuredM1Queue(runtime *identityruntime.Runtime, logger telemetry.Logger) (workflowQueue, error) {
	path := os.Getenv("M1_GENERATION_PROFILE")
	if path == "" {
		return configuredWorkflowQueue(runtime, logger, registeredWorkflowStages())
	}
	invalid := errors.New("invalid explicit M1 generation profile")
	if runtime == nil || runtime.Identity == nil {
		return nil, invalid
	}
	info, e := os.Stat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return nil, invalid
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return nil, invalid
	}
	var p m1Profile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&p) != nil {
		return nil, invalid
	}
	controls, e := p.executionControls()
	if e != nil {
		return nil, invalid
	}
	durations := make([]time.Duration, 6)
	for n, value := range []string{p.DatabaseTimeout, p.ScriptTimeout, p.ImageTimeout, p.VideoWait, p.VideoPollInterval, p.CompositionTimeout} {
		durations[n], e = time.ParseDuration(value)
		if e != nil || durations[n] <= 0 {
			return nil, invalid
		}
	}
	objects, e := filevault.NewLocalStore(p.ObjectDirectory)
	if e != nil {
		return nil, invalid
	}
	refs := creationstore.ReferenceQueries{}
	create, e := creationstore.NewService(runtime.Transactions, nil).InputConfigFromEnv(creationstore.InputPorts(runtime.Transactions, refs))
	if e != nil || !create.ExecutionInputConfigured() {
		return nil, invalid
	}
	asset := assets.New(application.AssetsConfig(runtime.Identity, runtime.Transactions, create), objects, filevault.DockerValidator{Image: p.MediaImage}, time.Now)
	key, e := base64.StdEncoding.DecodeString(os.Getenv("M1_EVIDENCE_KEY"))
	if e != nil || len(key) != 32 {
		return nil, invalid
	}
	cfg := application.M1GenerationConfig{Controls: controls, Models: p.Models, WorkspaceID: p.WorkspaceID, TaskID: p.TaskID, Objects: objects, Validator: filevault.DockerValidator{Image: p.MediaImage}, Clock: time.Now, BaseURL: os.Getenv("M1_BAILIAN_BASE_URL"), APIKey: os.Getenv("M1_BAILIAN_API_KEY"), Client: &http.Client{Timeout: durations[3]}, DatabaseTimeout: durations[0], ScriptTimeout: durations[1], ImageTimeout: durations[2], VideoWait: durations[3], VideoPollInterval: durations[4], Budget: p.Budget, Capture: ai.CaptureConfig{Key: key, KeyID: p.CaptureKeyID, MaxBytes: 65536, RetainBytes: 65536, SegmentBytes: 16384, FailureTimeout: durations[0]}, Composition: &media.CompositionRenderConfig{Directory: p.CompositionDirectory, Image: p.MediaImage, Timeout: durations[5], MaxInputBytes: 256 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 64 << 20}}
	cfg.TrackTaskWaits = true
	m1, e := application.NewM1MarketingRuntime(runtime.Transactions, create, asset, cfg)
	if e != nil {
		return nil, invalid
	}
	backend, e := application.NewTaskScopedWorkflowExecutionBackend(runtime.Transactions, create, p.WorkspaceID, p.TaskID)
	if e != nil {
		return nil, invalid
	}
	config, e := workflowWorkerConfigFromEnv()
	if e != nil {
		return nil, e
	}
	worker := &application.WorkflowWorker{Backend: application.WithM1Reconciliation(backend, m1.Reconcile, m1.SuspendedWait), Handlers: m1.Handlers, Config: config, Observe: func(event application.WorkflowWorkerEvent) {
		var fields map[string]string
		if event.ErrorKind != "" {
			fields = map[string]string{"error_kind": event.ErrorKind}
		}
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: event.Event, Outcome: event.Outcome, Fields: fields})
	}}
	if e = worker.Validate(); e != nil {
		return nil, invalid
	}
	return worker, nil
}
