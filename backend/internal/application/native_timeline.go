package application

import (
	"context"
	"database/sql"
	"reflect"
	"strconv"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

type NativeVideoPlanCandidate struct {
	VideoTaskID       string                   `json:"videoTaskId"`
	DocumentRevision  string                   `json:"documentRevision"`
	ProjectRevision   string                   `json:"projectRevision"`
	DocumentDigest    string                   `json:"documentDigest"`
	Plan              creation.NativeVideoPlan `json:"plan"`
	AdditionalCredits string                   `json:"additionalCredits"`
}

// Preview is read-only, binds the original task's frozen catalog facts, and
// does not save, confirm, quote, enqueue, reserve or call a provider.
func (s *Service) PreviewNativeVideoPlan(ctx context.Context, session identity.Session, wid, project string, in StoryboardProductionInput) (NativeVideoPlanCandidate, error) {
	var out NativeVideoPlanCandidate
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		doc, _, err := s.projectDocumentState(ctx, tx, wid, project, in, true, false)
		if err != nil {
			return err
		}
		b, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, wid, in.VideoTaskID, false)
		if err != nil {
			return err
		}
		if !found || b.ProjectID != project {
			return identity.ErrNotFound
		}
		p, err := m1NativeVideoPlan(doc.Content, b.Lines)
		if err != nil {
			return err
		}
		content := doc.Content
		content.NativeVideoPlan = &p
		coverage, err := storyboardCoverage(b, content)
		if err != nil {
			return err
		}
		out = NativeVideoPlanCandidate{VideoTaskID: in.VideoTaskID, DocumentRevision: doc.Revision, ProjectRevision: doc.ProjectRevision, DocumentDigest: doc.Digest, Plan: p, AdditionalCredits: strconv.FormatInt(coverage.AdditionalCredits, 10)}
		return nil
	})
	return out, err
}

func m1NativeVideoPlan(c creation.StoryboardContent, lines []billing.QuoteLineSnapshot) (creation.NativeVideoPlan, error) {
	line, err := m1StageLine(lines, "video.image_to_video")
	if err != nil {
		return creation.NativeVideoPlan{}, err
	}
	snapshot, err := catalog.InterpretExecutionConstraints(line.CapabilitySpec, line.TierSpec)
	if err != nil {
		return creation.NativeVideoPlan{}, err
	}
	seconds := []int{}
	// The registered adapter owns its transport shape. Catalog facts may only
	// narrow it; the compiler does not maintain another model support table.
	for n := 1; n <= 600; n++ {
		if !m1AdapterVideoSeconds(n) {
			continue
		}
		if catalog.ValidateVideoSeconds(snapshot.Constraints, n) == nil {
			seconds = append(seconds, n)
		}
	}
	digest := m1Digest(struct{ Capability, Tier, Constraints string }{line.CapabilityVersionID, line.TierVersionID, snapshot.Digest})
	return creation.PlanNativeVideo(c, seconds, digest)
}

func nativeTimelinePlan(c creation.StoryboardContent, lines []billing.QuoteLineSnapshot) (creation.NativeVideoPlan, error) {
	if c.NativeVideoPlan == nil {
		return creation.NativeVideoPlan{}, creation.ErrUnavailable
	}
	p, err := m1NativeVideoPlan(c, lines)
	if err != nil {
		return p, err
	}
	if !reflect.DeepEqual(p, *c.NativeVideoPlan) {
		return p, kernel.ErrConflict
	}
	return p, nil
}

// Only frozen document mappings may supply native request duration. Legacy
// recovery keeps its original planner; new submissions keep strict admission.
func m1TimelineShot(c creation.StoryboardContent, shot creation.StoryboardShot) (creation.NativeVideoShot, error) {
	if c.SchemaVersion != 2 || c.NativeVideoPlan == nil {
		return creation.NativeVideoShot{}, kernel.ErrConflict
	}
	if _, err := creation.ValidateStoryboardContent(c); err != nil {
		return creation.NativeVideoShot{}, err
	}
	for _, item := range c.NativeVideoPlan.Shots {
		if item.ShotID == shot.ID && item.EditStartMs == shot.StartMs && item.EditEndMs == shot.EndMs {
			return item, nil
		}
	}
	return creation.NativeVideoShot{}, kernel.ErrConflict
}
func m1RequestVideoSeconds(c creation.StoryboardContent, shot creation.StoryboardShot) (int, error) {
	if c.SchemaVersion == 2 {
		item, err := m1TimelineShot(c, shot)
		return item.NativeSeconds, err
	}
	return m1VideoSeconds(shot)
}
func m1FrozenTimelineSeconds(c creation.StoryboardContent, shot creation.StoryboardShot) (int, error) {
	if c.SchemaVersion == 2 {
		return m1RequestVideoSeconds(c, shot)
	}
	return m1FrozenVideoSeconds(shot)
}
func m1CompositionShot(c creation.StoryboardContent, shot creation.StoryboardShot, file filevault.ReadyFileVersion) (media.CompositionShot, error) {
	start, a := strconv.ParseInt(shot.StartMs, 10, 64)
	end, b := strconv.ParseInt(shot.EndMs, 10, 64)
	if a != nil || b != nil || end <= start {
		return media.CompositionShot{}, kernel.ErrInvalid
	}
	out := media.CompositionShot{File: file, DurationMS: end - start, Fit: "contain"}
	if c.SchemaVersion == 2 {
		item, err := m1TimelineShot(c, shot)
		if err != nil {
			return out, err
		}
		out.StartMS, _ = strconv.ParseInt(item.SourceStartMs, 10, 64)
		sourceEnd, _ := strconv.ParseInt(item.SourceEndMs, 10, 64)
		if sourceEnd-out.StartMS != end-start || sourceEnd > int64(item.NativeSeconds)*1000 {
			return out, kernel.ErrConflict
		}
	}
	return out, nil
}
func m1CompositionCaptions(c creation.StoryboardContent) []media.CompositionCaption {
	out := []media.CompositionCaption{}
	if c.SchemaVersion == 2 {
		if c.CaptionCues == nil {
			return out
		}
		for _, cue := range *c.CaptionCues {
			start, _ := strconv.ParseInt(cue.StartMs, 10, 64)
			end, _ := strconv.ParseInt(cue.EndMs, 10, 64)
			out = append(out, media.CompositionCaption{StartMS: start, EndMS: end, Text: cue.Text})
		}
		return out
	}
	for _, shot := range c.Shots {
		if shot.Dialogue == "" {
			continue
		}
		start, _ := strconv.ParseInt(shot.StartMs, 10, 64)
		end, _ := strconv.ParseInt(shot.EndMs, 10, 64)
		out = append(out, media.CompositionCaption{StartMS: start, EndMS: end, Text: shot.Dialogue})
	}
	return out
}
func m1CompositionTrack(c creation.StoryboardContent, track creation.StoryboardAudio, file filevault.ReadyFileVersion) (media.CompositionTrack, error) {
	start, a := strconv.ParseInt(track.StartMs, 10, 64)
	end, b := strconv.ParseInt(track.EndMs, 10, 64)
	offset, d := strconv.ParseInt(track.OffsetMs, 10, 64)
	if a != nil || b != nil || d != nil || end <= start || offset < 0 {
		return media.CompositionTrack{}, kernel.ErrInvalid
	}
	gain := 1000
	if c.SchemaVersion == 2 {
		if track.GainMilli == nil || *track.GainMilli < 0 || *track.GainMilli > 4000 || track.FileSHA256 != file.SHA256 {
			return media.CompositionTrack{}, kernel.ErrConflict
		}
		gain = *track.GainMilli
	}
	return media.CompositionTrack{File: file, StartMS: offset, AtMS: start, DurationMS: end - start, GainMilli: gain}, nil
}

func requireNativeTimelineCoverage(b billing.MarketingBudget, c creation.StoryboardContent) error {
	plan, err := nativeTimelinePlan(c, b.Lines)
	if err != nil {
		return err
	}
	line, err := m1StageLine(b.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	seconds, err := strconv.ParseInt(plan.TotalNativeSeconds, 10, 64)
	if err != nil {
		return kernel.ErrInvalid
	}
	return metering.RequireWithin(line.CapabilityCode, line.Unit, line.MaxQuantity, metering.Facts{Outputs: int64(len(plan.Shots)), DurationMS: seconds * 1000})
}
