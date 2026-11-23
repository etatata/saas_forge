package application

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func m1OutputSpec(c creation.StoryboardContent) (media.CompositionSpec, error) {
	ms, e := strconv.ParseInt(c.DurationMs, 10, 64)
	if e != nil || ms < 1 {
		return media.CompositionSpec{}, kernel.ErrConflict
	}
	width, height := 720, 1280
	if c.Resolution != "720p" {
		return media.CompositionSpec{}, kernel.ErrInvalid
	}
	switch c.AspectRatio {
	case "9:16":
	case "16:9":
		width, height = 1280, 720
	case "1:1":
		width, height = 720, 720
	default:
		return media.CompositionSpec{}, kernel.ErrInvalid
	}
	return media.CompositionSpec{Width: width, Height: height, FPS: 30, DurationMS: ms, Audio: len(c.AudioTracks) > 0}, nil
}

// Frozen commands already admitted under the original planner retain their
// graph identities and result recovery. This never authorizes a new POST.
func m1FrozenVideoSeconds(shot creation.StoryboardShot) (int, error) {
	start, a := strconv.ParseInt(shot.StartMs, 10, 64)
	end, b := strconv.ParseInt(shot.EndMs, 10, 64)
	if a != nil || b != nil || start < 0 || end <= start || end-start > 15000 {
		return 0, kernel.ErrInvalid
	}
	return int(max(int64(2), (end-start+999)/1000)), nil
}
func m1ProductionPlan(doc creation.StoryboardDocument, lines []billing.QuoteLineSnapshot) (workflow.DAGPlan, error) {
	if err := requireStoryboardNativeVideo(billing.MarketingBudget{Lines: lines}, doc.Content); err != nil {
		return workflow.DAGPlan{}, err
	}
	return m1FrozenProductionPlan(doc, lines)
}

func m1FrozenProductionPlan(doc creation.StoryboardDocument, lines []billing.QuoteLineSnapshot) (workflow.DAGPlan, error) {
	digest, e := creation.ValidateStoryboardContent(doc.Content)
	if e != nil || !doc.Confirmed || digest != doc.Digest {
		return workflow.DAGPlan{}, kernel.ErrConflict
	}
	spec, e := m1OutputSpec(doc.Content)
	if e != nil {
		return workflow.DAGPlan{}, e
	}
	line, e := m1StageLine(lines, "video.image_to_video")
	if e != nil {
		return workflow.DAGPlan{}, e
	}
	quantities := metering.Facts{Outputs: int64(len(doc.Content.Shots)), DurationMS: spec.DurationMS}
	if e = metering.RequireWithin(line.CapabilityCode, line.Unit, line.MaxQuantity, quantities); e != nil {
		return workflow.DAGPlan{}, e
	}
	p := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{}}
	parents := []string{}
	var nativeTotal int64
	for n, shot := range doc.Content.Shots {
		if shot.KeyframeVersionID == nil {
			return p, kernel.ErrConflict
		}
		seconds, e := m1FrozenTimelineSeconds(doc.Content, shot)
		if e != nil {
			return p, e
		}
		nativeTotal += int64(seconds)
		quantities.DurationMS = nativeTotal * 1000
		if e = metering.RequireWithin(line.CapabilityCode, line.Unit, line.MaxQuantity, quantities); e != nil {
			return p, e
		}
		key := m1NodeKey("video", n)
		parents = append(parents, key)
		p.Nodes = append(p.Nodes, workflow.DAGNodeSpec{Key: key, Kind: "video", InputDigest: m1NodeInput(doc.Digest, "video", shot.ID), SpecDigest: m1Digest(line.TierSpec), Parents: []string{}})
	}
	p.Nodes = append(p.Nodes, workflow.DAGNodeSpec{Key: "compose", Kind: "compose", InputDigest: m1NodeInput(doc.Digest, "compose", "confirmed"), SpecDigest: media.CompositionSpecDigest(spec), Parents: parents})
	return p, nil
}
func (g *m1Generator) production(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	var plan workflow.DAGPlan
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		scope, e := g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		doc, e := m1FrozenDocument(scope.input.Command.Storyboard)
		if e != nil {
			return e
		}
		if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, scope.input.Request, doc, g.cfg.Clock()); e != nil {
			return e
		}
		coverage := scope.input.Command.Production
		if coverage.IsSample() && (g.compose.Execute == nil || !g.cfg.TrackTaskWaits) {
			return creation.ErrUnavailable
		}
		if coverage == (workflow.ProductionScope{}) {
			plan, e = m1ProductionPlan(doc, scope.budget.Lines)
			return e
		}
		if e := requireStoryboardNativeVideo(scope.budget, doc.Content); e != nil {
			return e
		}
		staged, e := m1SampleProductionPlans(doc, scope.budget.Lines, coverage)
		plan = staged.First
		return e
	})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	return WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		if result.JobID != in.Job.JobID || result.WorkspaceID != in.Job.WorkspaceID {
			return kernel.ErrConflict
		}
		doc, e := m1FrozenDocument(in.Command.Storyboard)
		if e != nil {
			return e
		}
		if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, in.Request, doc, g.cfg.Clock()); e != nil {
			return e
		}
		_, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		return e
	}}, nil
}
func (g *m1Generator) productionContent(ctx context.Context, tx *sql.Tx, scope *m1GenerationScope) error {
	doc, e := m1FrozenDocument(scope.input.Command.Storyboard)
	if e != nil {
		return e
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, scope.input.Job.WorkspaceID, scope.input.Request, doc, g.cfg.Clock()); e != nil {
		return e
	}
	coverage := scope.input.Command.Production
	plans, e := m1SampleProductionPlans(doc, scope.budget.Lines, coverage)
	if e != nil {
		return e
	}
	node := scope.input.Command.Node
	kind := "video"
	if scope.recovery != nil {
		kind = workflow.TaskWaitRecoveryVideo
	}
	if node == nil || node.Kind != kind {
		return kernel.ErrConflict
	}
	shots := doc.Content.Shots
	offset := 0
	plan := plans.First
	if coverage.IsSample() {
		if len(scope.samplePrefix.clips) != 0 {
			offset = coverage.FirstShotCount
			shots, plan = shots[offset:], plans.Continuation
		} else {
			shots = shots[:coverage.FirstShotCount]
		}
	}
	for n, shot := range shots {
		if node.Key == m1NodeKey("video", n+offset) {
			expected := plan.Nodes[n]
			if node.InputDigest != expected.InputDigest || node.SpecDigest != expected.SpecDigest {
				return kernel.ErrConflict
			}
			scope.document = doc.Content
			scope.shot = shot
			return nil
		}
	}
	return kernel.ErrConflict
}
func (g *m1Generator) compositionPlan(ctx context.Context, in WorkflowStageInput) (media.CompositionPlan, error) {
	var plan media.CompositionPlan
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		scope, e := g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		plan, e = g.compositionRecipe(ctx, tx, in, scope)
		if e != nil {
			return e
		}
		node := in.Command.Node

		creates := creationstore.New(tx, creationstore.References{})
		task, e := creates.LockTaskWorkSource(ctx, in.Job.WorkspaceID, in.Job.VideoTaskID)
		if e != nil {
			return e
		}
		source := media.VersionSource{WorkScope: media.WorkScope{WorkspaceID: in.Job.WorkspaceID, ProjectID: in.Command.ProjectID, RequestID: in.Job.RequestID, TaskID: in.Job.VideoTaskID, TaskKind: task.Kind, VariantKey: task.VariantKey}, CompositionOrigin: media.CompositionOrigin{RunID: in.Job.RunID, GraphID: in.Command.GraphID, NodeKey: node.Key, InputDigest: node.InputDigest, SpecDigest: node.SpecDigest}}
		source.ProductionRange = workProductionRange(scope.input.Command.Production)
		if len(scope.samplePrefix.clips) != 0 {
			source.ProductionRange = continuedFilmRange(scope.input.Command.Production)
		}
		if scope.recovery != nil {
			source.NodeKind = workflow.TaskWaitRecoveryCompose
			if source.ProductionRange != (media.ProductionRange{}) {
				source.ProductionRange.UnitID = scope.recovery.UnitID
			}
		}
		version, e := media.PrepareWorkVersionTx(ctx, mediastore.New(tx), source)
		if e != nil {
			return e
		}
		_, e = media.BindCompositionPlanTx(ctx, mediastore.New(tx), in.Job.WorkspaceID, version.ID, plan)
		return e
	})
	return plan, e
}

func (g *m1Generator) compositionRecipe(ctx context.Context, tx *sql.Tx, in WorkflowStageInput, scope m1GenerationScope) (media.CompositionPlan, error) {
	doc, e := m1FrozenDocument(scope.input.Command.Storyboard)
	if e != nil {
		return media.CompositionPlan{}, e
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, scope.input.Request, doc, g.cfg.Clock()); e != nil {
		return media.CompositionPlan{}, e
	}
	coverage := scope.input.Command.Production
	plans, e := m1SampleProductionPlans(doc, scope.budget.Lines, coverage)
	if e != nil {
		return media.CompositionPlan{}, e
	}
	expected := plans.First
	content := doc.Content
	commandKind, commandDigest := "storyboard_production", doc.Digest
	composeKind := "compose"
	continued := len(scope.samplePrefix.clips) != 0
	if continued {
		commandKind = workflow.SampleContinuationCommand
		expected = plans.Continuation
	}
	if scope.recovery != nil {
		commandKind, composeKind = workflow.TaskWaitRecoveryKind, workflow.TaskWaitRecoveryCompose
	}
	if scope.repair != nil {
		expected, e = m1FrozenRepairPlan(*scope.repair, scope.budget.Lines)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		m, e := g.repairMaterialization(ctx, tx, *scope.repair)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		content = m.Content
		commandKind, commandDigest = "stage_start", scope.repair.command.Digest
	}
	node := in.Command.Node
	final := expected.Nodes[len(expected.Nodes)-1]
	if node == nil || node.Kind != composeKind || node.Key != final.Key || node.InputDigest != final.InputDigest || node.SpecDigest != final.SpecDigest {
		return media.CompositionPlan{}, fmt.Errorf("composition source check 1: %w", kernel.ErrConflict)
	}
	graph, e := workflowstore.New(tx).ReadDAG(ctx, in.Job.WorkspaceID, in.Command.GraphID)
	if e != nil {
		return media.CompositionPlan{}, e
	}
	if graph.Scope.CommandKind != commandKind || graph.Scope.CommandDigest != commandDigest {
		return media.CompositionPlan{}, fmt.Errorf("composition source check 2: %w", kernel.ErrConflict)
	}
	nodes, e := workflowstore.New(tx).ReadDAGNodes(ctx, graph, graph.CurrentCycle)
	if e != nil {
		return media.CompositionPlan{}, e
	}
	files := filevaultstore.NewVersionIdentityQueries(tx)
	creates := creationstore.New(tx, creationstore.References{})
	shots := content.Shots
	offset := 0
	sample := coverage.IsSample() && !continued
	var spec media.CompositionSpec
	if sample {
		shots = shots[:coverage.FirstShotCount]
		spec, e = m1SampleOutputSpec(content, coverage.FirstEndMS)
	} else {
		spec, e = m1OutputSpec(content)
	}
	if e != nil {
		return media.CompositionPlan{}, e
	}
	manifest := media.CompositionManifest{Schema: 1, WorkspaceID: in.Job.WorkspaceID, Output: spec, Shots: []media.CompositionShot{}, Tracks: []media.CompositionTrack{}, Captions: []media.CompositionCaption{}}
	if continued {
		offset = coverage.FirstShotCount
		shots = shots[offset:]
		manifest.Shots = append(manifest.Shots, scope.samplePrefix.clips...)
	}
	for n, shot := range shots {
		key := m1NodeKey("video", n+offset)
		if scope.recovery != nil {
			published, err := waitRecoveryStageOutput(ctx, creates, graph.Scope, scope.recovery.lineage, nodes, key, shot.ID, "video")
			if err != nil {
				return media.CompositionPlan{}, err
			}
			output := published.Output
			fact, err := files.ReadyFileVersion(ctx, output.WorkspaceID, output.FileID, output.FileVersionID)
			if err != nil {
				return media.CompositionPlan{}, err
			}
			if fact.SHA256 != output.Digest || fact.ByteSize != output.ByteSize {
				return media.CompositionPlan{}, kernel.ErrConflict
			}
			item, err := m1CompositionShot(content, shot, fact)
			if err != nil {
				return media.CompositionPlan{}, err
			}
			manifest.Shots = append(manifest.Shots, item)
			continue
		}
		job := ""
		for _, candidate := range nodes {
			if candidate.Key == key && candidate.State == "succeeded" {
				job = candidate.JobID
			}
		}
		output, found, e := creates.FindStageOutput(ctx, in.Job.WorkspaceID, job)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		if !found || output.Kind != "video" || output.ItemKey != shot.ID {
			return media.CompositionPlan{}, fmt.Errorf("composition source check 3: %w", kernel.ErrConflict)
		}
		if _, found, e = creates.FindStagePublication(ctx, in.Job.WorkspaceID, job); e != nil {
			return media.CompositionPlan{}, e
		} else if !found {
			return media.CompositionPlan{}, fmt.Errorf("composition source check 4: %w", kernel.ErrConflict)
		}
		fact, e := files.ReadyFileVersion(ctx, in.Job.WorkspaceID, output.FileID, output.FileVersionID)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		if fact.SHA256 != output.Digest {
			return media.CompositionPlan{}, fmt.Errorf("composition source check 5: %w", kernel.ErrConflict)
		}
		if scope.repair != nil {
			if e = g.requireRepairOutputCompletion(ctx, tx, output); e != nil {
				return media.CompositionPlan{}, e
			}
		}
		item, err := m1CompositionShot(content, shot, fact)
		if err != nil {
			return media.CompositionPlan{}, err
		}
		manifest.Shots = append(manifest.Shots, item)
	}
	if sample {
		manifest.Captions = m1SampleCaptions(content, coverage.FirstEndMS)
	} else {
		manifest.Captions = m1CompositionCaptions(content)
	}
	for _, track := range content.AudioTracks {
		if sample {
			start, err := m1ParseMS(track.StartMs)
			if err != nil {
				return media.CompositionPlan{}, kernel.ErrInvalid
			}
			if start >= coverage.FirstEndMS {
				continue
			}
		}
		handle, e := filevaultstore.NewReaderStore(tx).LocalReader(ctx, g.cfg.Objects, in.Job.WorkspaceID, track.FileVersionID)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		_ = handle
		fact, e := m1ReadyVersion(ctx, tx, in.Job.WorkspaceID, track.FileVersionID)
		if e != nil {
			return media.CompositionPlan{}, e
		}
		item, err := m1CompositionTrack(content, track, fact)
		if err != nil {
			return media.CompositionPlan{}, err
		}
		if sample {
			var included bool
			item, included = m1SampleTrack(item, coverage.FirstEndMS)
			if !included {
				continue
			}
		}
		manifest.Tracks = append(manifest.Tracks, item)
	}
	return compileM1Composition(manifest)
}

func compileM1Composition(manifest media.CompositionManifest) (media.CompositionPlan, error) {
	return media.CompileComposition(manifest, media.CompositionLimits{MaxDurationMS: 600000, MaxWidth: 4096, MaxHeight: 4096, MaxInputs: 400, MaxCaptionBytes: 3000000})
}

// File identity and ready-state checks remain owned by filevault's query port.
func m1ReadyVersion(ctx context.Context, tx *sql.Tx, wid, version string) (filevault.ReadyFileVersion, error) {
	return filevaultstore.ReadyVersion(ctx, tx, wid, version)
}

func m1ParseMS(value string) (int64, error) { return strconv.ParseInt(value, 10, 64) }
