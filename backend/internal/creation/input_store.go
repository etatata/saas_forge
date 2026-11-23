package creation

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
)

var draftID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func validInput(in InputWrite) (int64, error) {
	revision, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
	if err != nil || revision < 0 || revision == math.MaxInt64 || strconv.FormatInt(revision, 10) != in.ExpectedRevision || (in.Mode != "guided" && in.Mode != "advanced") {
		return 0, identity.ErrInvalid
	}
	c := in.Content
	if c.LicenseRegion != nil || c.ProductionProfile != nil || c.SamplePolicy != "" {
		return 0, identity.ErrInvalid
	}
	if c.ProductionProfileKey != nil && (c.SkillVersionID == nil || !productionProfileKey.MatchString(*c.ProductionProfileKey)) {
		return 0, identity.ErrInvalid
	}
	if !utf8.ValidString(c.Prompt) || utf8.RuneCountInString(c.Prompt) > 8000 || len(c.Attachments) > 20 || len(c.Mentions) > 32 || len(c.Preferences) > 32 {
		return 0, identity.ErrInvalid
	}
	if c.SkillVersionID != nil && !projectID.MatchString(*c.SkillVersionID) {
		return 0, identity.ErrInvalid
	}
	seen := map[string]bool{}
	for _, a := range c.Attachments {
		if !projectID.MatchString(a.ID) || seen[a.ID] || !utf8.ValidString(a.Name) || utf8.RuneCountInString(a.Name) < 1 || utf8.RuneCountInString(a.Name) > 255 || (a.UploadID == nil) != (a.FileVersionID == nil) {
			return 0, identity.ErrInvalid
		}
		if a.UploadID != nil && (!projectID.MatchString(*a.UploadID) || !projectID.MatchString(*a.FileVersionID)) {
			return 0, identity.ErrInvalid
		}
		seen[a.ID] = true
	}
	seen = map[string]bool{}
	for _, m := range c.Mentions {
		if (m.Kind != "product" && m.Kind != "store" && m.Kind != "brand" && m.Kind != "character") || !projectID.MatchString(m.ID) || !projectID.MatchString(m.VersionID) || seen[m.Kind+":"+m.ID] {
			return 0, identity.ErrInvalid
		}
		seen[m.Kind+":"+m.ID] = true
	}
	for key, value := range c.Preferences {
		if len(key) < 1 || len(key) > 64 || !utf8.ValidString(key) || !json.Valid(value) {
			return 0, identity.ErrInvalid
		}
	}
	raw, err := json.Marshal(c.Preferences)
	if err != nil || len(raw) > 8192 {
		return 0, identity.ErrInvalid
	}
	if containsInputControl(c.Prompt) {
		return 0, identity.ErrInvalid
	}
	for _, a := range c.Attachments {
		if containsInputControl(a.Name) {
			return 0, identity.ErrInvalid
		}
	}
	return revision, nil
}
func containsInputControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return true
		}
	}
	return false
}

func (s *Service) loadInput(ctx context.Context, store InputStore, uid, wid, id string, lock bool) (InputDraft, error) {
	row, err := store.ReadInput(ctx, wid, uid, id, lock)
	if err != nil {
		return InputDraft{}, err
	}
	out := InputDraft{InputDraftMetadata: row.Metadata}
	if out.SchemaVersion == 0 {
		out.LegacyContent = row.LegacyContent
		return out, nil
	}
	content, err := s.DecodeInputDraft(wid, uid, id, out.Revision, row.Ciphertext)
	if err != nil {
		return out, err
	}
	out.Content = &content
	return out, nil
}
func (s *Service) withInputs(ctx context.Context, session identity.Session, wid string, fn func(InputStore) error) error {
	if !s.inputsEnabled() {
		return ErrUnavailable
	}
	return s.inputs.ports.Within(ctx, session, wid, fn)
}

func (s *Service) GetInput(ctx context.Context, session identity.Session, wid, id string) (InputDraft, error) {
	if !draftID.MatchString(id) {
		return InputDraft{}, identity.ErrInvalid
	}
	if !s.inputsEnabled() {
		return InputDraft{}, ErrUnavailable
	}
	var out InputDraft
	err := s.withInputs(ctx, session, wid, func(store InputStore) error {
		var err error
		out, err = s.loadInput(ctx, store, session.UserID, wid, id, false)
		return err
	})
	return out, err
}

func (s *Service) SaveInput(ctx context.Context, session identity.Session, wid, id string, in InputWrite) (InputDraft, error) {
	expected, err := validInput(in)
	if err != nil || !draftID.MatchString(id) {
		return InputDraft{}, identity.ErrInvalid
	}
	if !s.inputsEnabled() {
		return InputDraft{}, ErrUnavailable
	}
	// Keep arrays/maps stable in the public contract, including the empty draft.
	if in.Content.Attachments == nil {
		in.Content.Attachments = []InputAttachment{}
	}
	if in.Content.Mentions == nil {
		in.Content.Mentions = []InputMention{}
	}
	if in.Content.Preferences == nil {
		in.Content.Preferences = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(in.Content)
	if err != nil {
		return InputDraft{}, identity.ErrInvalid
	}
	var out InputDraft
	err = s.withInputs(ctx, session, wid, func(store InputStore) error {
		row, err := store.ReadInput(ctx, wid, session.UserID, id, true)
		current := int64(0)
		if errors.Is(err, identity.ErrNotFound) {
			if expected != 0 {
				return identity.ErrConflict
			}
		} else if err != nil {
			return err
		} else {
			current, err = strconv.ParseInt(row.Metadata.Revision, 10, 64)
			if err != nil || row.Metadata.SchemaVersion != 1 || current != expected {
				return identity.ErrConflict
			}
		}
		next := strconv.FormatInt(current+1, 10)
		encrypted, err := s.sealInput(wid, session.UserID, id, next, raw)
		if err != nil {
			return err
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		if err = store.WriteInput(ctx, wid, session.UserID, id, in.Mode, current, now, encrypted); err != nil {
			return err
		}
		out, err = s.loadInput(ctx, store, session.UserID, wid, id, false)
		return err
	})
	return out, err
}
