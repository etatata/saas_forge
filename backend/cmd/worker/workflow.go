package main

import (
	"context"
	"errors"
	"os"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/telemetry"
)

// M1 provider/media stages are registered here by 8.3.3 after their own gates.
// An empty registry never claims generation jobs or pretends mail enables them.
func registeredWorkflowStages() []application.WorkflowStageHandler { return nil }

func configuredWorkflowQueue(runtime *identityruntime.Runtime, logger telemetry.Logger, handlers []application.WorkflowStageHandler) (workflowQueue, error) {
	if len(handlers) == 0 {
		return nil, nil
	}
	if runtime == nil {
		return nil, application.ErrWorkerUnavailable
	}
	config, err := workflowWorkerConfigFromEnv()
	if err != nil {
		return nil, err
	}
	create, err := creation.New(nil, nil).InputConfigFromEnv(creation.InputPorts{})
	if err != nil {
		return nil, err
	}
	if !create.ExecutionInputConfigured() {
		return nil, application.ErrWorkerUnavailable
	}
	w := &application.WorkflowWorker{Backend: application.NewWorkflowExecutionBackend(runtime.Transactions, create), Handlers: handlers, Config: config, Observe: func(event application.WorkflowWorkerEvent) {
		var fields map[string]string
		if event.ErrorKind != "" {
			fields = map[string]string{"error_kind": event.ErrorKind}
		}
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: event.Event, Outcome: event.Outcome, Fields: fields})
	}}
	if err := w.Validate(); err != nil {
		return nil, err
	}
	return w, nil
}

func workflowWorkerConfigFromEnv() (application.WorkflowWorkerConfig, error) {
	var out application.WorkflowWorkerConfig
	for key, destination := range map[string]*time.Duration{
		"WORKFLOW_POLL_INTERVAL":      &out.PollInterval,
		"WORKFLOW_LEASE_TTL":          &out.LeaseTTL,
		"WORKFLOW_HEARTBEAT_INTERVAL": &out.HeartbeatInterval,
		"WORKFLOW_DATABASE_TIMEOUT":   &out.DatabaseTimeout,
		"WORKFLOW_JOB_TIMEOUT":        &out.JobTimeout,
		"WORKFLOW_SHUTDOWN_TIMEOUT":   &out.ShutdownTimeout,
	} {
		value := os.Getenv(key)
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return application.WorkflowWorkerConfig{}, errors.New("workflow worker requires explicit finite process configuration")
		}
		*destination = d
	}
	return out, nil
}
