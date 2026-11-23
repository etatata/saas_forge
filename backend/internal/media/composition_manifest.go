package media

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

type CompositionSpec struct {
	Width, Height, FPS int
	DurationMS         int64
	Audio              bool
}
type CompositionShot struct {
	File                filevault.ReadyFileVersion
	StartMS, DurationMS int64
	Fit                 string
}
type CompositionTrack struct {
	File                      filevault.ReadyFileVersion
	StartMS, AtMS, DurationMS int64
	GainMilli                 int
}
type CompositionCaption struct {
	StartMS, EndMS int64
	Text           string
}

// CompositionManifest contains only exact file facts and declared editing data.
// No user path, URL, codec command or filter expression is accepted.
type CompositionManifest struct {
	Schema      int
	WorkspaceID string
	Output      CompositionSpec
	Shots       []CompositionShot
	Tracks      []CompositionTrack
	Captions    []CompositionCaption
}

// Limits are explicitly supplied by trusted composition configuration. They do
// not replace the request's frozen commercial or license limits.
type CompositionLimits struct {
	MaxDurationMS                                   int64
	MaxWidth, MaxHeight, MaxInputs, MaxCaptionBytes int
}
type CompositionPlan struct {
	canonical               []byte
	inputDigest, specDigest string
}

func (p CompositionPlan) InputDigest() string { return p.inputDigest }
func (p CompositionPlan) SpecDigest() string  { return p.specDigest }
func (p CompositionPlan) ShotFrames() []int64 { return compositionShotFrames(p.Manifest()) }
func compositionShotFrames(m CompositionManifest) []int64 {
	out := make([]int64, len(m.Shots))
	var elapsed, previous int64
	for n, shot := range m.Shots {
		elapsed += shot.DurationMS
		boundary := (elapsed*int64(m.Output.FPS) + 500) / 1000
		out[n] = boundary - previous
		previous = boundary
	}
	return out
}
func (p CompositionPlan) Manifest() CompositionManifest {
	var out CompositionManifest
	_ = json.Unmarshal(p.canonical, &out)
	return out
}
func compositionDigest(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func CompileComposition(m CompositionManifest, l CompositionLimits) (CompositionPlan, error) {
	if l.MaxDurationMS < 1 || l.MaxDurationMS > 600000 || l.MaxWidth < 2 || l.MaxWidth > 4096 || l.MaxHeight < 2 || l.MaxHeight > 4096 || l.MaxInputs < 1 || l.MaxCaptionBytes < 1 {
		return CompositionPlan{}, kernel.ErrInvalid
	}
	spec := m.Output
	if m.Schema != 1 || !workID.MatchString(m.WorkspaceID) ||
		spec.DurationMS < 1 || spec.DurationMS > l.MaxDurationMS || spec.Width < 2 || spec.Width > l.MaxWidth || spec.Width%2 != 0 ||
		spec.Height < 2 || spec.Height > l.MaxHeight || spec.Height%2 != 0 || spec.FPS < 1 || spec.FPS > 60 || len(m.Shots) < 1 ||
		len(m.Shots) > l.MaxInputs || len(m.Tracks) > l.MaxInputs-len(m.Shots) || spec.Audio != (len(m.Tracks) > 0) {
		return CompositionPlan{}, kernel.ErrInvalid
	}
	seen := map[string]filevault.ReadyFileVersion{}
	validFile := func(f filevault.ReadyFileVersion, kind string) bool {
		if f.WorkspaceID != m.WorkspaceID || !workID.MatchString(f.FileID) || !workID.MatchString(f.VersionID) ||
			!workDigest.MatchString(f.SHA256) || f.ByteSize < 1 || f.Kind != kind {
			return false
		}
		if old, found := seen[f.VersionID]; found && old != f {
			return false
		}
		seen[f.VersionID] = f
		return true
	}
	remaining := spec.DurationMS
	for _, shot := range m.Shots {
		if !validFile(shot.File, "video") || shot.StartMS < 0 || shot.StartMS > l.MaxDurationMS || shot.DurationMS < 1 ||
			shot.DurationMS > remaining || shot.StartMS > l.MaxDurationMS-shot.DurationMS || (shot.Fit != "contain" && shot.Fit != "cover") {
			return CompositionPlan{}, kernel.ErrInvalid
		}
		remaining -= shot.DurationMS
	}
	if remaining != 0 {
		return CompositionPlan{}, kernel.ErrInvalid
	}
	for _, frames := range compositionShotFrames(m) {
		if frames < 1 {
			return CompositionPlan{}, kernel.ErrInvalid
		}
	}
	for _, track := range m.Tracks {
		if !validFile(track.File, "audio") || track.StartMS < 0 || track.DurationMS < 1 || track.DurationMS > spec.DurationMS ||
			track.StartMS > l.MaxDurationMS-track.DurationMS || track.AtMS < 0 || track.AtMS > spec.DurationMS-track.DurationMS ||
			track.GainMilli < 0 || track.GainMilli > 4000 {
			return CompositionPlan{}, kernel.ErrInvalid
		}
	}
	remainingText := l.MaxCaptionBytes
	for _, caption := range m.Captions {
		if caption.StartMS < 0 || caption.EndMS <= caption.StartMS || caption.EndMS > spec.DurationMS || caption.Text == "" ||
			!utf8.ValidString(caption.Text) || len(caption.Text) > remainingText {
			return CompositionPlan{}, kernel.ErrInvalid
		}
		for _, r := range caption.Text {
			if unicode.IsControl(r) && r != '\n' {
				return CompositionPlan{}, kernel.ErrInvalid
			}
		}
		remainingText -= len(caption.Text)
	}
	canonical, err := json.Marshal(m)
	if err != nil {
		return CompositionPlan{}, kernel.ErrInvalid
	}
	rawSpec, err := json.Marshal(spec)
	if err != nil {
		return CompositionPlan{}, kernel.ErrInvalid
	}
	return CompositionPlan{canonical: canonical, inputDigest: compositionDigest(canonical), specDigest: compositionDigest(rawSpec)}, nil
}
