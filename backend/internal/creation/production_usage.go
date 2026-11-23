package creation

import (
	"strconv"
	"unicode/utf8"

	"dianying.local/backend/internal/kernel"
)

// ProductionUsage measures creative content without interpreting prices or units.
type ProductionUsage struct {
	Shots, DurationMS, Characters      int64
	NarratedShots, NarrationDurationMS int64
}

func StoryboardUsage(c StoryboardContent) (ProductionUsage, error) {
	ms, err := strconv.ParseInt(c.DurationMs, 10, 64)
	if err != nil || ms < 1 || ms > 600000 || strconv.FormatInt(ms, 10) != c.DurationMs || len(c.Shots) < 1 || len(c.Shots) > 200 {
		return ProductionUsage{}, kernel.ErrInvalid
	}
	out := ProductionUsage{Shots: int64(len(c.Shots)), DurationMS: ms}
	for _, shot := range c.Shots {
		if shot.Dialogue == "" {
			continue
		}
		start, e1 := strconv.ParseInt(shot.StartMs, 10, 64)
		end, e2 := strconv.ParseInt(shot.EndMs, 10, 64)
		if e1 != nil || e2 != nil || start < 0 || end <= start || end > ms || strconv.FormatInt(start, 10) != shot.StartMs || strconv.FormatInt(end, 10) != shot.EndMs {
			return ProductionUsage{}, kernel.ErrInvalid
		}
		out.Characters += int64(utf8.RuneCountInString(shot.Dialogue))
		out.NarratedShots++
		out.NarrationDurationMS += end - start
	}
	return out, nil
}
