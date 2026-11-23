package main

import (
	"context"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/identityruntime"
)

func TestWorkerWorkflowConfigurationHasNoImplicitEnablementOrDurations(t *testing.T) {
	keys := map[string]string{"WORKFLOW_POLL_INTERVAL": "100ms", "WORKFLOW_LEASE_TTL": "3s", "WORKFLOW_HEARTBEAT_INTERVAL": "500ms", "WORKFLOW_DATABASE_TIMEOUT": "1s", "WORKFLOW_JOB_TIMEOUT": "30s", "WORKFLOW_SHUTDOWN_TIMEOUT": "2s"}
	for k, v := range keys {
		t.Setenv(k, v)
	}
	config, err := workflowWorkerConfigFromEnv()
	if err != nil || config.LeaseTTL != 3*time.Second || config.JobTimeout != 30*time.Second {
		t.Fatal("explicit process controls were not loaded", err)
	}
	for key, value := range keys {
		t.Setenv(key, "")
		if _, err := workflowWorkerConfigFromEnv(); err == nil {
			t.Fatal("missing process control gained an implicit default", key)
		}
		t.Setenv(key, value)
	}
	t.Setenv("WORKFLOW_LEASE_TTL", "invalid-private-value")
	if queue, err := configuredWorkflowQueue(nil, nil, nil); err != nil || queue != nil {
		t.Fatal("empty handler registry enabled work or read irrelevant configuration", err)
	}
	h := application.WorkflowStageHandler{Execute: func(context.Context, application.WorkflowStageInput) (application.WorkflowStageResult, error) {
		t.Fatal("bootstrap invoked handler")
		return application.WorkflowStageResult{}, nil
	}}
	if _, err := configuredWorkflowQueue(nil, nil, []application.WorkflowStageHandler{h}); err == nil {
		t.Fatal("handler enabled without database runtime")
	}
	if _, err := configuredWorkflowQueue(&identityruntime.Runtime{}, nil, []application.WorkflowStageHandler{h}); err == nil {
		t.Fatal("invalid process configuration was accepted")
	}
}
