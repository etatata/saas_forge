package media

import (
	"math"

	"dianying.local/backend/internal/kernel"
)

type InspectionWindow struct {
	StartMS int64 `json:"startMs"`
	EndMS   int64 `json:"endMs"`
	Full    bool  `json:"full"`
}

// PlanInspectionPlayback uses the edited timeline of the published composition
// and the measured file duration. A zero window indicates no complete shot fits.
func PlanInspectionPlayback(plan CompositionPlan, durationMS, targetMS int64) (InspectionWindow, error) {
	m := plan.Manifest()
	if m.Output.FPS < 1 || durationMS < 1 || durationMS > 600000 || targetMS < 1 || targetMS > 600000 {
		return InspectionWindow{}, kernel.ErrInvalid
	}
	// The compositor permits one frame or 50ms variation in container bounds.
	tolerance := math.Max(math.Ceil(1000/float64(m.Output.FPS)), 50)
	if math.Abs(float64(durationMS-m.Output.DurationMS)) > tolerance {
		return InspectionWindow{}, kernel.ErrConflict
	}
	if durationMS <= targetMS {
		return InspectionWindow{EndMS: durationMS, Full: true}, nil
	}
	var end, timelineMS, frames int64
	fps := int64(m.Output.FPS)
	shotFrames := plan.ShotFrames()
	for i, shot := range m.Shots[:len(m.Shots)-1] {
		timelineMS += shot.DurationMS
		frames += shotFrames[i]
		// Use the encoded cut rather than including the next shot when the
		// renderer rounds a nominal cut down. Millisecond precision rounds
		// fractional frame boundaries down to keep the next frame out.
		boundary := frames * 1000 / fps
		if timelineMS > targetMS || (frames*1000+fps-1)/fps > targetMS {
			break
		}
		end = boundary
	}
	return InspectionWindow{EndMS: end}, nil
}
