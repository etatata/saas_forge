package assets

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

type GenerationReferenceStore interface {
	facts.DraftMentionStore
	LoadProfileVersion(context.Context, string, string, string) (facts.ProfileVersion, error)
	StoryboardCharacterStore
}

// All names/facts are transient. The accepted entity/version and its files are
// resolved without consulting a current version or matching an ordinary name.
type GenerationReference struct {
	Kind, ID, VersionID, Revision, Name, Text string
	Files                                     []ProfileFile
}

func ResolveGenerationReference(ctx context.Context, store GenerationReferenceStore, wid, kind, id, version string) (GenerationReference, error) {
	var out GenerationReference
	if store == nil || !objectKey.MatchString(wid) || !objectKey.MatchString(id) || !objectKey.MatchString(version) || kind != "character" && !validProfileKind(kind) {
		return out, identity.ErrInvalid
	}
	fact, found, e := store.FindDraftMention(ctx, wid, kind, id, version)
	if e != nil {
		return out, e
	}
	if !found {
		return out, identity.ErrNotFound
	}
	out = GenerationReference{Kind: kind, ID: id, VersionID: version, Files: []ProfileFile{}}
	if kind == "character" {
		image, voice, e := store.StoryboardCharacterFiles(ctx, wid, id, version)
		if e != nil {
			return out, e
		}
		if !profileName(fact.Name) {
			return out, identity.ErrInvalid
		}
		out.Name = fact.Name
		raw, _ := json.Marshal(struct {
			Name string `json:"name"`
		}{fact.Name})
		out.Text = string(raw)
		out.Files = append(out.Files, ProfileFile{Role: "character_image", FileVersionID: image})
		if voice != nil {
			out.Files = append(out.Files, ProfileFile{Role: "character_voice", FileVersionID: *voice})
		}
		return out, nil
	}
	if fact.SchemaVersion != 2 {
		return out, ErrUnavailable
	}
	v, e := store.LoadProfileVersion(ctx, wid, id, version)
	if e != nil {
		return out, e
	}
	if v.ID != version || v.ProfileID != id || v.SchemaVersion != 2 {
		return out, identity.ErrConflict
	}
	raw, e := decodeProfileData(v.Data, "")
	if e != nil {
		return out, e
	}
	other, e := decodeProfileData(fact.Data, "")
	if e != nil || string(raw) != string(other) {
		return out, identity.ErrConflict
	}
	var data ProfileData
	if json.Unmarshal(raw, &data) != nil {
		return out, ErrUnavailable
	}
	out.Name = data.Name
	out.Text = string(raw)
	out.Revision = v.Revision
	for _, file := range v.Files {
		role := ""
		switch kind + ":" + file.Role {
		case "product:image":
			role = "product_image"
		case "store:photo":
			role = "store_photo"
		case "brand:logo":
			role = "brand_logo"
		case "brand:light_logo":
			role = "brand_light_logo"
		case "brand:dark_logo":
			role = "brand_dark_logo"
		default:
			return out, identity.ErrInvalid
		}
		out.Files = append(out.Files, ProfileFile{Role: role, FileVersionID: file.FileVersionID})
	}
	return out, nil
}
