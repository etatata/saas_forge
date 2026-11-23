package creation

import (
	"bytes"
	"encoding/json"
	"strings"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

type StoryboardCaptionCue struct {
	ID           string `json:"id"`
	AudioTrackID string `json:"audioTrackId"`
	StartMs      string `json:"startMs"`
	EndMs        string `json:"endMs"`
	Text         string `json:"text"`
}

// A document refers to an exact published declaration, never client rules or
// the current skill head. The original request is independently checked at use.
type StoryboardProfileReference struct {
	SkillVersionID string `json:"skillVersionId"`
	ProfileKey     string `json:"profileKey"`
	Digest         string `json:"digest"`
}

// Keep strict nested decoding after extending the schema. In particular, even
// null or zero-valued v2 fields must not be silently discarded by a v1 edit.
func (c *StoryboardContent) UnmarshalJSON(raw []byte) error {
	type content StoryboardContent
	var decoded content
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	if decoded.SchemaVersion == 1 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		if fields["captionCues"] != nil || fields["productionProfile"] != nil || fields["captionAlignments"] != nil || fields["nativeVideoPlan"] != nil {
			return identity.ErrInvalid
		}
		var tracks []map[string]json.RawMessage
		if err := json.Unmarshal(fields["audioTracks"], &tracks); err != nil {
			return err
		}
		for _, track := range tracks {
			if track["role"] != nil || track["gainMilli"] != nil || track["fileSha256"] != nil {
				return identity.ErrInvalid
			}
		}
	}
	*c = StoryboardContent(decoded)
	return nil
}

func storyboardSHA(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func validateStoryboardTimeline(c StoryboardContent, total int64) error {
	if c.SchemaVersion == 1 {
		if c.CaptionCues != nil || c.ProductionProfile != nil || c.CaptionAlignments != nil || c.NativeVideoPlan != nil {
			return identity.ErrInvalid
		}
		for _, track := range c.AudioTracks {
			if track.Role != "" || track.GainMilli != nil || track.FileSHA256 != "" {
				return identity.ErrInvalid
			}
		}
		return nil
	}
	p := c.ProductionProfile
	if p == nil || !projectID.MatchString(p.SkillVersionID) || !productionProfileKey.MatchString(p.ProfileKey) || !storyboardSHA(p.Digest) || c.CaptionCues == nil || *c.CaptionCues == nil || len(*c.CaptionCues) > 1000 {
		return identity.ErrInvalid
	}
	tracks := map[string]StoryboardAudio{}
	for _, track := range c.AudioTracks {
		if track.GainMilli == nil || *track.GainMilli < 0 || *track.GainMilli > 4000 || !storyboardSHA(track.FileSHA256) {
			return identity.ErrInvalid
		}
		switch track.Role {
		case "narration", "background_music", "sound_effect":
		default:
			return identity.ErrInvalid
		}
		start, _ := documentInteger(track.StartMs)
		end, _ := documentInteger(track.EndMs)
		for _, other := range tracks {
			otherStart, _ := documentInteger(other.StartMs)
			otherEnd, _ := documentInteger(other.EndMs)
			if track.Role == "narration" && other.Role == "narration" && start < otherEnd && otherStart < end {
				return identity.ErrInvalid
			}
		}
		tracks[track.ID] = track
	}
	seen, previousEnd := map[string]bool{}, int64(0)
	for _, cue := range *c.CaptionCues {
		start, e1 := documentInteger(cue.StartMs)
		end, e2 := documentInteger(cue.EndMs)
		track, found := tracks[cue.AudioTrackID]
		trackStart, _ := documentInteger(track.StartMs)
		trackEnd, _ := documentInteger(track.EndMs)
		if !draftID.MatchString(cue.ID) || seen[cue.ID] || !documentText(cue.Text, 1000) || strings.TrimSpace(cue.Text) == "" || e1 != nil || e2 != nil || start < previousEnd || end <= start || end > total || !found || track.Role != "narration" || start < trackStart || end > trackEnd {
			return identity.ErrInvalid
		}
		seen[cue.ID], previousEnd = true, end
	}
	return validateNarrationAlignmentEvidence(c)
}

// ValidateStoryboardProfileReference consumes the catalog's authorized query
// result; persistence and SQL stay in the existing adapters.
func ValidateStoryboardProfileReference(ref StoryboardProfileReference, skill catalog.DraftSkill) error {
	if !skill.Available || skill.VersionID == nil || *skill.VersionID != ref.SkillVersionID {
		return ErrUnavailable
	}
	for _, profile := range skill.ProductionProfiles {
		if profile.Key != ref.ProfileKey {
			continue
		}
		digest, err := catalog.ProductionProfileDigest(profile)
		if err != nil || digest != ref.Digest {
			return identity.ErrConflict
		}
		return nil
	}
	return ErrUnavailable
}
