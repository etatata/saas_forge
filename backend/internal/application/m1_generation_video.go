package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func m1VideoSeconds(shot creation.StoryboardShot) (int, error) {
	start, a := strconv.ParseInt(shot.StartMs, 10, 64)
	end, b := strconv.ParseInt(shot.EndMs, 10, 64)
	if a != nil || b != nil || start < 0 || end <= start {
		return 0, kernel.ErrInvalid
	}
	return ai.M1VideoSeconds(end - start)
}

// Candidate planning shares the registered adapter's transport boundary without
// adding another ai integration surface or a parallel model support table.
func m1AdapterVideoSeconds(seconds int) bool {
	_, err := ai.M1VideoSeconds(int64(seconds) * 1000)
	return err == nil
}

// An existing external identity can only be queried; it cannot receive a new
// submission permit. Preserve the original admitted request when recovering it.
func m1RecoveryVideoSeconds(scope m1GenerationScope) (int, error) {
	if scope.externalID != "" {
		return m1FrozenTimelineSeconds(scope.document, scope.shot)
	}
	if len(scope.history) > 0 {
		return 0, ai.ErrSubmissionUnknown
	}
	return m1RequestVideoSeconds(scope.document, scope.shot)
}

func m1NativeResolution(raw json.RawMessage) (string, error) {
	var spec struct {
		Resolution             string `json:"resolution"`
		ProviderResolutionTier string `json:"providerResolutionTier"`
	}
	if json.Unmarshal(raw, &spec) != nil {
		return "", kernel.ErrInvalid
	}
	value := spec.ProviderResolutionTier
	if value == "" {
		value = spec.Resolution
	}
	if value != "720P" {
		return "", kernel.ErrForbidden
	}
	return value, nil
}
func m1SubmitRequestID(scope m1GenerationScope) string {
	for _, observation := range scope.history {
		if observation.RequestID != "" {
			return observation.RequestID
		}
	}
	return ""
}
func (g *m1Generator) video(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	scope, e := g.prepare(ctx, in, "video")
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if scope.cached != nil {
		raw, e := filevault.ReadVerified(g.cfg.Objects, scope.cached.FileVersionID, scope.cached.Digest, scope.cached.ByteSize)
		if e != nil {
			return WorkflowStageResult{}, e
		}
		file, e := filevault.ValidateGenerated(ctx, g.cfg.Objects, g.cfg.Validator, filevault.GeneratedIdentity{WorkspaceID: scope.cached.WorkspaceID, CreatorID: scope.creator, FileID: scope.cached.FileID, VersionID: scope.cached.FileVersionID}, bytes.NewReader(raw))
		if e != nil {
			return WorkflowStageResult{}, e
		}
		if e = g.restoreCachedSuccess(scope); e != nil {
			return WorkflowStageResult{}, e
		}
		if wait, e := g.controlWait(ctx, scope, false); e != nil {
			return WorkflowStageResult{}, e
		} else if wait != nil {
			return *wait, nil
		}
		return g.mediaPublication(scope, *scope.cached, file), nil
	}
	if scope.sampleSource != nil && len(scope.history) != 0 && scope.history[len(scope.history)-1].DefinitivelyFailed() {
		return failedSampleVideo(scope), nil
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, g.cfg.VideoWait)
	defer cancel()
	seconds, e := m1RecoveryVideoSeconds(scope)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	resolution, e := m1NativeResolution(scope.line.TierSpec)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	capture, e := g.capture(scope)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	adapter, e := ai.NewBailianAdapter(ai.BailianConfig{BaseURL: g.cfg.BaseURL, APIKey: g.cfg.APIKey, Model: scope.attempt.Selection.Model, HTTPClient: g.cfg.Client, Capture: capture, CaptureTimeout: g.cfg.DatabaseTimeout, Constraints: scope.policy, References: scope.references})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	external, request := scope.externalID, m1SubmitRequestID(scope)
	if external == "" {
		if len(scope.history) > 0 {
			return WorkflowStageResult{}, ai.ErrSubmissionUnknown
		}
		var handle filevault.ReadHandle
		e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if scope.shot.KeyframeVersionID == nil {
				return kernel.ErrConflict
			}
			fact, e := filevaultstore.ReadyVersion(ctx, tx, in.Job.WorkspaceID, *scope.shot.KeyframeVersionID)
			if e != nil {
				return e
			}
			if fact.Kind != "image" || fact.ByteSize > 20<<20 {
				return kernel.ErrInvalid
			}
			handle, e = filevaultstore.NewReaderStore(tx).LocalReader(ctx, g.cfg.Objects, in.Job.WorkspaceID, fact.VersionID)
			return e
		})
		if e != nil {
			return WorkflowStageResult{}, e
		}
		raw, e := handle.Read()
		if e != nil {
			return WorkflowStageResult{}, e
		}
		if len(raw) > 20<<20 {
			return WorkflowStageResult{}, kernel.ErrInvalid
		}
		if scope.compiled == nil {
			return WorkflowStageResult{}, creation.ErrShotRuleUnavailable
		}
		prompt := scope.compiled.MotionPrompt
		refs, e := m1FrameMedia(scope, raw)
		if e != nil {
			return WorkflowStageResult{}, e
		}
		submitted, e := adapter.Submit(requestCtx, ai.SubmitRequest{Prompt: prompt, References: refs, Duration: seconds, Resolution: resolution})
		external, request = submitted.ExternalID, submitted.RequestID
		if e != nil {
			state := submissionErrorState(e)
			if scope.sampleSource != nil && !errors.Is(e, ai.ErrSubmissionRejected) {
				state = "unknown"
			}
			observed := g.observe(scope, request, external, state)
			if scope.sampleSource != nil && state == "rejected" && external == "" && observed == nil {
				return failedSampleVideo(scope), nil
			}
			return g.controlledError(ctx, scope, e)
		}
		if e = g.observe(scope, request, external, "accepted"); e != nil {
			return WorkflowStageResult{}, e
		}
	} else if len(scope.history) > 0 {
		state := scope.history[len(scope.history)-1].State
		if state == "failed" || state == "rejected" || state == "succeeded" {
			return WorkflowStageResult{}, kernel.ErrConflict
		}
	}
	wait := requestCtx
	var status ai.ProviderStatus
	for {
		status, e = adapter.Query(wait, external)
		if e != nil {
			_ = g.observe(scope, request, external, "unknown")
			return g.controlledError(ctx, scope, e)
		}
		switch status.Status {
		case "SUCCEEDED":
			goto succeeded
		case "FAILED", "CANCELED":
			observed := g.observe(scope, request, external, "failed")
			if scope.sampleSource != nil {
				if observed != nil {
					return WorkflowStageResult{}, observed
				}
				return failedSampleVideo(scope), nil
			}
			return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
		case "PENDING", "RUNNING":
			if scope.controlled {
				if e = g.observe(scope, request, external, "accepted"); e != nil {
					return WorkflowStageResult{}, e
				}
				return g.controlledError(ctx, scope, ai.ErrSubmissionUnknown)
			}
		default:
			_ = g.observe(scope, request, external, "unknown")
			return g.controlledError(ctx, scope, ai.ErrSubmissionUnknown)
		}
		timer := time.NewTimer(g.cfg.VideoPollInterval)
		select {
		case <-wait.Done():
			timer.Stop()
			_ = g.observe(scope, request, external, "unknown")
			return WorkflowStageResult{}, ai.ErrSubmissionUnknown
		case <-timer.C:
		}
	}
succeeded:
	usage, e := adapter.NormalizeUsage(status)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	normalized, e := ai.NativeUsageFrom("video.image_to_video", usage)
	if e != nil || normalized.VideoSeconds != int64(seconds) || normalized.ResolutionTier != 720 {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	if e = g.recordUsage(scope, usage); e != nil {
		return WorkflowStageResult{}, e
	}
	artifacts, e := adapter.FetchArtifacts(requestCtx, status)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if len(artifacts) != 1 || artifacts[0].Kind != "video" {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	id := filevault.GeneratedIdentity{WorkspaceID: in.Job.WorkspaceID, CreatorID: scope.creator, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, e := filevault.ValidateGenerated(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(artifacts[0].Bytes))
	if e != nil {
		return WorkflowStageResult{}, e
	}
	actual, e := file.Record()
	if e != nil {
		return WorkflowStageResult{}, e
	}
	// Provider billing resolution is not a promise of exact pixel geometry.
	// The native duration must cover the confirmed edit; final geometry is local.
	start, _ := m1ParseMS(scope.shot.StartMs)
	end, _ := m1ParseMS(scope.shot.EndMs)
	duration := int64(actual.Media.DurationSeconds*1000 + 0.5)
	if duration < end-start || duration > int64(seconds)*1000+1000 {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	output := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: in.Job.WorkspaceID, ProjectID: in.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, RunID: in.Job.RunID, JobID: in.Job.JobID, AttemptID: scope.attempt.ID, CreatorID: scope.creator, Kind: "video", ItemKey: scope.shot.ID, InputDigest: scope.attempt.Metadata.InputDigest, Digest: actual.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: actual.ByteSize, ContentType: actual.Media.ContentType, Width: actual.Media.Width, Height: actual.Media.Height, DurationMS: duration, CreatedAt: g.cfg.Clock()}
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		output, e = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output)
		return e
	})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if e = g.observe(scope, request, external, "succeeded"); e != nil {
		return WorkflowStageResult{}, e
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	return g.mediaPublication(scope, output, file), nil
}

func failedSampleVideo(scope m1GenerationScope) WorkflowStageResult {
	return WorkflowStageResult{Status: "failed", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		attempt := scope.attempt
		if result.Status != "failed" || result.WorkspaceID != attempt.WorkspaceID || result.RunID != attempt.RunID || result.JobID != attempt.JobID {
			return kernel.ErrConflict
		}
		store := aistore.New(tx)
		history, err := store.ReadSubmissionHistory(ctx, result.WorkspaceID, attempt.ID)
		if err != nil {
			return err
		}
		if len(history) == 0 || !history[len(history)-1].DefinitivelyFailed() {
			return kernel.ErrConflict
		}
		if _, found, err := store.FindNativeUsage(ctx, result.WorkspaceID, attempt.ID); err != nil {
			return err
		} else if found {
			return kernel.ErrConflict
		}
		_, found, err := creationstore.New(tx, creationstore.References{}).FindStageOutput(ctx, result.WorkspaceID, result.JobID)
		if err != nil {
			return err
		}
		if found {
			return kernel.ErrConflict
		}
		return nil
	}}
}
