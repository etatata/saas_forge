// Package stagefixture publishes isolated, synthetic workflow evidence for tests
// of downstream authorization. It never sends a provider request.
package stagefixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"strings"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type pngDecoder struct{}

func (pngDecoder) Validate(_ context.Context, path, mime string) (filevault.Media, error) {
	file, err := os.Open(path)
	if err != nil {
		return filevault.Media{}, err
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		return filevault.Media{}, err
	}
	return filevault.Media{Kind: "image", ContentType: mime, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Streams: 1}, nil
}

func PublishMarketingPreview(ctx context.Context, txs workflowstore.LeaseTransactions, objects *filevault.LocalStore, wid, project, task, creator string) error {
	return publishMarketingPreview(ctx, txs, objects, wid, project, task, creator, "stage_start", "keyframe", false)
}

func PublishPartialMarketingPreview(ctx context.Context, txs workflowstore.LeaseTransactions, objects *filevault.LocalStore, wid, project, task, creator string) error {
	return publishMarketingPreview(ctx, txs, objects, wid, project, task, creator, "stage_start", "keyframe", true)
}

func PublishMarketingJointRegeneration(ctx context.Context, txs workflowstore.LeaseTransactions, objects *filevault.LocalStore, wid, project, task, creator string) error {
	return publishMarketingPreview(ctx, txs, objects, wid, project, task, creator, workflow.MarketingRegenerationKind, workflow.RegenerationKeyframeKind, false)
}

func publishMarketingPreview(ctx context.Context, txs workflowstore.LeaseTransactions, objects *filevault.LocalStore, wid, project, task, creator, rootKind, frameKind string, partial bool) error {
	content := creation.StoryboardContent{SchemaVersion: 1, LicenseRegion: "CN", Script: "已发布的合成测试脚本", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p",
		Shots:      []creation.StoryboardShot{{ID: "fixture-shot", Title: "已发布测试镜头", StartMs: "0", EndMs: "6000", CharacterIDs: []string{}}},
		Characters: []creation.StoryboardCharacter{}, AudioTracks: []creation.StoryboardAudio{}}
	digest, err := creation.ValidateStoryboardContent(content)
	if err != nil {
		return err
	}
	fixed := strings.Repeat("a", 64)
	leases := workflowstore.NewTaskLeases(txs, wid, task)
	var graph string
	complete := func(kind, capability string, out creation.StageOutput, publish func(*sql.Tx, workflow.JobResult) error) error {
		job, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: kind}}, 30*time.Second)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		return workflowstore.WithinLeaseTx(ctx, txs, func(tx *sql.Tx) error {
			_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
				attempt, err := prepareAttempt(ctx, tx, wid, project, job, capability, result.CreatedAt)
				if err != nil {
					return err
				}
				out.ID, out.WorkspaceID, out.ProjectID, out.TaskID, out.RequestID = kernel.NewID(), wid, project, task, result.RequestID
				out.RunID, out.JobID, out.AttemptID, out.CreatorID, out.InputDigest, out.CreatedAt = result.RunID, result.JobID, attempt.ID, creator, fixed, result.CreatedAt
				if err := publish(tx, result); err != nil {
					return err
				}
				creates := creationstore.New(tx, creationstore.References{})
				out, err = creation.StageOutputTx(ctx, creates, out)
				if err != nil {
					return err
				}
				if err := creation.PublishStageOutputTx(ctx, creates, out, result.ID); err != nil {
					return err
				}
				// Downstream tests enter after synthetic preview consumption.
				return creates.ConsumeStageOutput(ctx, out, result.ID)
			})
			return err
		})
	}
	script := creation.StageOutput{Kind: "script", ItemKey: "script", Digest: digest, Content: &content}
	if err := complete(rootKind, "script.generate", script, func(tx *sql.Tx, result workflow.JobResult) error {
		plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{
			{Key: "frame_0", Kind: frameKind, InputDigest: fixed, SpecDigest: fixed},
		}}
		if partial {
			plan.Nodes = append(plan.Nodes, workflow.DAGNodeSpec{Key: "frame_1", Kind: frameKind, InputDigest: fixed, SpecDigest: fixed, Parents: []string{"frame_0"}})
		}
		dag, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		graph = dag.ID
		return err
	}); err != nil {
		return err
	}
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		return err
	}
	pngSHA := sha256.Sum256(pngBytes.Bytes())
	pngSize := int64(pngBytes.Len())
	id := filevault.GeneratedIdentity{WorkspaceID: wid, CreatorID: creator, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	imageFile, err := filevault.ValidateGeneratedImage(ctx, objects, pngDecoder{}, id, &pngBytes)
	if err != nil {
		return err
	}
	frame := creation.StageOutput{Kind: "keyframe", ItemKey: content.Shots[0].ID, Digest: hex.EncodeToString(pngSHA[:]),
		FileID: id.FileID, FileVersionID: id.VersionID, ContentType: "image/png", ByteSize: pngSize, Width: 4, Height: 4}
	err = complete(frameKind, "image.generate", frame, func(tx *sql.Tx, result workflow.JobResult) error {
		if _, err := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), imageFile); err != nil {
			return err
		}
		return workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), result, frame.Digest)
	})
	if err != nil || !partial {
		return err
	}
	if err := workflowstore.WithinLeaseTx(ctx, txs, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		_, err := workflow.ReconcileDAGTx(ctx, jobs, wid, graph)
		return err
	}); err != nil {
		return err
	}
	job, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: frameKind}}, 30*time.Second)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrNotFound
	}
	return workflowstore.WithinLeaseTx(ctx, txs, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		if _, err := workflow.CompleteJobTx(ctx, jobs, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "failed"}, nil); err != nil {
			return err
		}
		_, err := workflow.ReconcileDAGTx(ctx, jobs, wid, graph)
		return err
	})
}

func prepareAttempt(ctx context.Context, tx *sql.Tx, wid, project string, job workflow.LeasedJob, capability string, at time.Time) (ai.Attempt, error) {
	budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, wid, job.VideoTaskID, false)
	if err != nil {
		return ai.Attempt{}, err
	}
	if !found || budget.ProjectID != project {
		return ai.Attempt{}, kernel.ErrNotFound
	}
	var line billing.QuoteLineSnapshot
	for _, item := range budget.Lines {
		if item.CapabilityCode == capability {
			line = item
			break
		}
	}
	choice, err := catalogreadmodel.New(tx).ReadExecutionSelection(ctx, line.CapabilityVersionID, line.TierVersionID, "bailian", "bailian-m1-cn-beijing", "cn-beijing")
	if err != nil {
		return ai.Attempt{}, err
	}
	return ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: wid, RunID: job.RunID,
		JobID: job.JobID, UnitID: budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(choice)}, at)
}
