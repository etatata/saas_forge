package ai

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"strconv"
	"time"
)

// NativeUsage is a closed numeric projection, never the provider's arbitrary
// usage dictionary. It describes observed quantities, not a reconciled bill.
type NativeUsage struct{ InputTokens, OutputTokens, ImageCount, VideoSeconds, VideoCount, ResolutionTier int64 }
type UsageObservation struct {
	WorkspaceID, AttemptID, Capability string
	NativeUsage
	ObservedAt time.Time
}
type NativeUsageStore interface {
	LockAttempt(context.Context, string, string) (Attempt, bool, error)
	FindNativeUsage(context.Context, string, string) (UsageObservation, bool, error)
	InsertNativeUsage(context.Context, UsageObservation) error
}

func NativeUsageFrom(capability string, raw NormalizedUsage) (NativeUsage, error) {
	var out NativeUsage
	read := func(key string) (int64, bool) {
		text, ok := raw.Units[key]
		if !ok {
			return 0, false
		}
		n, e := strconv.ParseInt(text, 10, 64)
		return n, e == nil && n >= 0 && strconv.FormatInt(n, 10) == text
	}
	switch capability {
	case "script.generate":
		a, ok := read("input_tokens")
		b, other := read("output_tokens")
		if !ok || !other || a < 1 || a > 128000 || b < 1 || b > 16384 {
			return out, ErrInvalidProviderOutput
		}
		out.InputTokens = a
		out.OutputTokens = b
	case "image.generate":
		n, ok := read("image_count")
		if !ok || n != 1 {
			return out, ErrInvalidProviderOutput
		}
		out.ImageCount = n
	case "video.image_to_video":
		seconds, ok := read("duration")
		count, other := read("video_count")
		resolution, known := read("SR")
		input, inputKnown := read("input_video_duration")
		output, outputKnown := read("output_video_duration")
		if !ok || !other || !known || !inputKnown || !outputKnown || seconds < 2 || seconds > 15 || count != 1 || (resolution != 720 && resolution != 1080) || input != 0 || output != seconds {
			return out, ErrInvalidProviderOutput
		}
		out.VideoSeconds = seconds
		out.VideoCount = count
		out.ResolutionTier = resolution
	default:
		return out, ErrInvalidConfig
	}
	return out, nil
}
func RecordNativeUsageTx(ctx context.Context, s NativeUsageStore, in UsageObservation) (UsageObservation, error) {
	if s == nil || !attemptUUID.MatchString(in.WorkspaceID) || !attemptUUID.MatchString(in.AttemptID) || in.ObservedAt.IsZero() {
		return UsageObservation{}, kernel.ErrInvalid
	}
	a, found, e := s.LockAttempt(ctx, in.WorkspaceID, in.AttemptID)
	if e != nil {
		return UsageObservation{}, e
	}
	if !found {
		return UsageObservation{}, kernel.ErrNotFound
	}
	if in.Capability != a.Selection.CapabilityCode {
		return UsageObservation{}, kernel.ErrConflict
	}
	u := in.NativeUsage
	valid := false
	switch in.Capability {
	case "script.generate":
		valid = u.InputTokens > 0 && u.InputTokens <= 128000 && u.OutputTokens > 0 && u.OutputTokens <= 16384 && u.ImageCount == 0 && u.VideoSeconds == 0 && u.VideoCount == 0 && u.ResolutionTier == 0
	case "image.generate":
		valid = u.ImageCount == 1 && u.InputTokens == 0 && u.OutputTokens == 0 && u.VideoSeconds == 0 && u.VideoCount == 0 && u.ResolutionTier == 0
	case "video.image_to_video":
		valid = u.VideoCount == 1 && u.VideoSeconds >= 2 && u.VideoSeconds <= 15 && (u.ResolutionTier == 720 || u.ResolutionTier == 1080) && u.InputTokens == 0 && u.OutputTokens == 0 && u.ImageCount == 0
	}
	if !valid {
		return UsageObservation{}, kernel.ErrInvalid
	}
	old, found, e := s.FindNativeUsage(ctx, in.WorkspaceID, in.AttemptID)
	if e != nil {
		return UsageObservation{}, e
	}
	if found {
		if old.NativeUsage != u || old.Capability != in.Capability {
			return UsageObservation{}, kernel.ErrConflict
		}
		return old, nil
	}
	in.ObservedAt = in.ObservedAt.UTC().Truncate(time.Microsecond)
	if e = s.InsertNativeUsage(ctx, in); e != nil {
		return UsageObservation{}, e
	}
	return in, nil
}
