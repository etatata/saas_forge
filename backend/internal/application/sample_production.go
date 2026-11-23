package application

import (
	"slices"
	"strconv"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
)

func (s *Service) requireSampleQuoteReady(policy string, plan catalog.MarketingPlan) error {
	if policy == "" {
		return nil
	}
	if policy != plan.SamplePolicy || catalog.ValidateMarketingPlan(plan) != nil {
		return kernel.ErrConflict
	}
	duration, _ := strconv.ParseInt(plan.DurationMs, 10, 64)
	if !s.sampleProductionReady && duration > catalog.SampleFirstV1WindowMS {
		return creation.ErrUnavailable
	}
	return nil
}

func freezeM1ProductionScope(doc creation.StoryboardDocument, policy, unit string) (workflow.ProductionScope, error) {
	if policy == "" {
		return workflow.ProductionScope{}, nil
	}
	if policy != catalog.SampleFirstV1 {
		return workflow.ProductionScope{}, kernel.ErrConflict
	}
	split, err := creation.PlanStoryboardSample(doc, catalog.SampleFirstV1WindowMS)
	if err != nil {
		return workflow.ProductionScope{}, err
	}
	return workflow.ProductionScope{
		UnitID: unit, WindowMS: catalog.SampleFirstV1WindowMS, DurationMS: split.DurationMS,
		FirstEndMS: split.FirstEndMS, FirstShotCount: split.FirstShotCount,
	}, nil
}

func workProductionRange(s workflow.ProductionScope) media.ProductionRange {
	if s == (workflow.ProductionScope{}) {
		return media.ProductionRange{}
	}
	purpose := media.FinalProduction
	if s.IsSample() {
		purpose = media.SampleProduction
	}
	return media.ProductionRange{Purpose: purpose, UnitID: s.UnitID, EndMS: s.FirstEndMS, DurationMS: s.DurationMS}
}

func continuedFilmRange(s workflow.ProductionScope) media.ProductionRange {
	return media.ProductionRange{Purpose: media.FinalProduction, UnitID: s.UnitID, EndMS: s.DurationMS, DurationMS: s.DurationMS}
}

func requireM1ProductionScope(command workflow.ExecutionCommand, policy, unit string) error {
	if command.RepairID != "" || len(command.Storyboard) == 0 ||
		(policy == "" && command.Production == (workflow.ProductionScope{})) {
		return nil
	}
	doc, err := m1FrozenDocument(command.Storyboard)
	if err != nil {
		return err
	}
	expected, err := freezeM1ProductionScope(doc, policy, unit)
	if err != nil || expected != command.Production {
		return kernel.ErrConflict
	}
	return nil
}

type sampleProductionPlans struct {
	First, Full, Continuation workflow.DAGPlan
	Reuse                     []string
}

func m1SampleProductionPlans(doc creation.StoryboardDocument, lines []billing.QuoteLineSnapshot, s workflow.ProductionScope) (sampleProductionPlans, error) {
	full, err := m1FrozenProductionPlan(doc, lines)
	if err != nil {
		return sampleProductionPlans{}, err
	}
	plans := sampleProductionPlans{First: full, Full: full}
	if s == (workflow.ProductionScope{}) {
		return plans, nil
	}
	expected, err := freezeM1ProductionScope(doc, catalog.SampleFirstV1, s.UnitID)
	if err != nil || expected != s {
		return sampleProductionPlans{}, kernel.ErrConflict
	}
	if !s.IsSample() {
		return plans, nil
	}
	spec, err := m1SampleOutputSpec(doc.Content, s.FirstEndMS)
	if err != nil {
		return sampleProductionPlans{}, err
	}
	plans.Reuse = slices.Clone(full.Nodes[len(full.Nodes)-1].Parents[:s.FirstShotCount])
	nodes := slices.Clone(full.Nodes[:s.FirstShotCount])
	nodes = append(nodes, workflow.DAGNodeSpec{
		Key: workflow.SampleComposeNode, Kind: "compose", Parents: slices.Clone(plans.Reuse),
		InputDigest: m1NodeInput(doc.Digest, "compose", workflow.SampleComposeNode),
		SpecDigest:  media.CompositionSpecDigest(spec),
	})
	plans.First = workflow.DAGPlan{Nodes: nodes}
	final := full.Nodes[len(full.Nodes)-1]
	final.Parents = slices.Clone(final.Parents[s.FirstShotCount:])
	remaining := slices.Clone(full.Nodes[s.FirstShotCount : len(full.Nodes)-1])
	plans.Continuation = workflow.DAGPlan{Nodes: append(remaining, final)}
	return plans, nil
}

func m1SampleOutputSpec(content creation.StoryboardContent, end int64) (media.CompositionSpec, error) {
	spec, err := m1OutputSpec(content)
	if err != nil {
		return spec, err
	}
	spec.DurationMS = end
	spec.Audio = slices.ContainsFunc(content.AudioTracks, func(track creation.StoryboardAudio) bool {
		start, _ := strconv.ParseInt(track.StartMs, 10, 64)
		return start < end
	})
	return spec, nil
}

func m1SampleTrack(track media.CompositionTrack, end int64) (media.CompositionTrack, bool) {
	if track.AtMS >= end {
		return media.CompositionTrack{}, false
	}
	track.DurationMS = min(track.DurationMS, end-track.AtMS)
	return track, true
}

func m1SampleCaptions(content creation.StoryboardContent, end int64) []media.CompositionCaption {
	captions := m1CompositionCaptions(content)
	var included []media.CompositionCaption
	for _, caption := range captions {
		if caption.StartMS < end {
			caption.EndMS = min(caption.EndMS, end)
			included = append(included, caption)
		}
	}
	return included
}
