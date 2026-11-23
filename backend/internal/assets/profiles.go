package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/assets/facts"

	"dianying.local/backend/internal/identity"
)

type ProfileVersionInput struct {
	ExpectedRevision string          `json:"expectedRevision"`
	Data             json.RawMessage `json:"data"`
	Files            []ProfileFile   `json:"files"`
}

var profilePrice = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func validProfileKind(kind string) bool {
	return kind == "product" || kind == "store" || kind == "brand"
}
func profileName(name string) bool {
	return utf8.ValidString(name) && len([]rune(name)) >= 1 && len([]rune(name)) <= 255 && !strings.ContainsFunc(name, unicode.IsControl)
}
func decodeProfileData(raw []byte, fallback string) ([]byte, error) {
	if !utf8.Valid(raw) || len(raw) > 256*1024 {
		return nil, identity.ErrInvalid
	}
	var fields ProfileData
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&fields) != nil {
		return nil, identity.ErrInvalid
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return nil, identity.ErrInvalid
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil, identity.ErrInvalid
	}
	for _, value := range values {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, identity.ErrInvalid
		}
	}
	if value, ok := values["price"]; ok && (bytes.Equal(value, []byte(`""`)) || fields.Price == "") {
		return nil, identity.ErrInvalid
	}
	if _, ok := values["currency"]; ok && fields.Currency != "CNY" {
		return nil, identity.ErrInvalid
	}
	if _, ok := values["brandId"]; ok && fields.BrandID == "" {
		return nil, identity.ErrInvalid
	}
	if fields.PromotionEndsAt != nil {
		deadline := fields.PromotionEndsAt.UTC()
		if deadline.IsZero() || deadline.Year() < 1 || deadline.Year() > 9999 {
			return nil, identity.ErrInvalid
		}
		fields.PromotionEndsAt = &deadline
	}
	if _, ok := values["name"]; !ok {
		fields.Name = fallback
	}
	fields.Name = strings.TrimSpace(fields.Name)
	if !profileName(fields.Name) || len(fields.Price) > 128 || (fields.Price != "" && (!profilePrice.MatchString(fields.Price) || fields.Currency != "CNY")) || (fields.Currency != "" && fields.Currency != "CNY") {
		return nil, identity.ErrInvalid
	}
	if utf8.RuneCountInString(fields.Description) > 8000 || utf8.RuneCountInString(fields.SellingPoints) > 8000 || utf8.RuneCountInString(fields.OpeningHours) > 2000 || utf8.RuneCountInString(fields.Address) > 2000 || utf8.RuneCountInString(fields.Features) > 8000 || utf8.RuneCountInString(fields.SalesStatus) > 128 || utf8.RuneCountInString(fields.BrandColor) > 128 || len(fields.StoreIDs) > 100 {
		return nil, identity.ErrInvalid
	}
	if fields.BrandID != "" && !objectKey.MatchString(fields.BrandID) {
		return nil, identity.ErrInvalid
	}
	for _, id := range fields.StoreIDs {
		if !objectKey.MatchString(id) {
			return nil, identity.ErrInvalid
		}
	}
	return json.Marshal(fields)
}
func (s *Service) CreateProfile(ctx context.Context, session identity.Session, wid, kind, name string, keys ...string) (Profile, error) {
	name = strings.TrimSpace(name)
	if !validProfileKind(kind) || !profileName(name) {
		return Profile{}, identity.ErrInvalid
	}
	key, keyErr := profileReceiptKey(keys)
	if keyErr != nil {
		return Profile{}, keyErr
	}
	payload, _ := json.Marshal([]string{kind, name})
	out := Profile{ID: identity.NewID(), WorkspaceID: wid, Kind: kind, Name: name, Revision: "0"}
	err := s.with(ctx, session, wid, func(tx Store) error {
		stored, err := readProfileReceipt(ctx, tx, session, wid, "profile.create", key, payload)
		if err != nil {
			return err
		}
		if stored != nil {
			return json.Unmarshal(stored, &out)
		}
		if _, err := tx.InsertProfile(ctx, out.ID, wid, session.UserID, kind, name); err != nil {
			return err
		}
		if err := assetAudit(ctx, tx, session, wid, out.ID, "profile_created"); err != nil {
			return err
		}
		return saveProfileReceipt(ctx, tx, session, wid, "profile.create", key, payload, out)
	})
	return out, err
}

func (s *Service) GetProfile(ctx context.Context, session identity.Session, wid, pid string) (Profile, error) {
	if !objectKey.MatchString(pid) {
		return Profile{}, identity.ErrInvalid
	}
	var out Profile
	err := s.with(ctx, session, wid, func(tx Store) error { var err error; out, err = tx.LoadProfile(ctx, wid, pid); return err })
	return out, err
}
func (s *Service) GetProfileVersion(ctx context.Context, session identity.Session, wid, pid, vid string) (ProfileVersion, error) {
	if !objectKey.MatchString(pid) || !objectKey.MatchString(vid) {
		return ProfileVersion{}, identity.ErrInvalid
	}
	var out ProfileVersion
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = tx.LoadProfileVersion(ctx, wid, pid, vid)
		return err
	})
	return out, err
}

// CreateProfileVersion is retained for internal callers; public editing requires an explicit revision.
func (s *Service) CreateProfileVersion(ctx context.Context, session identity.Session, wid, pid string, raw []byte) (ProfileVersion, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return ProfileVersion{}, identity.ErrInvalid
	}
	var files []ProfileFile
	if data, ok := fields["files"]; ok {
		if json.Unmarshal(data, &files) != nil {
			return ProfileVersion{}, identity.ErrInvalid
		}
		delete(fields, "files")
	}
	raw, _ = json.Marshal(fields)
	return s.saveProfileVersion(ctx, session, wid, pid, ProfileVersionInput{Data: raw, Files: files}, false, "")
}
func (s *Service) SaveProfileVersion(ctx context.Context, session identity.Session, wid, pid string, in ProfileVersionInput, keys ...string) (ProfileVersion, error) {
	key, err := profileReceiptKey(keys)
	if err != nil {
		return ProfileVersion{}, err
	}
	return s.saveProfileVersion(ctx, session, wid, pid, in, true, key)
}
func (s *Service) saveProfileVersion(ctx context.Context, session identity.Session, wid, pid string, in ProfileVersionInput, explicit bool, key string) (ProfileVersion, error) {
	if !objectKey.MatchString(pid) || len(in.Files) > 20 {
		return ProfileVersion{}, identity.ErrInvalid
	}
	var expected int64
	var err error
	if explicit {
		var fields map[string]json.RawMessage
		if json.Unmarshal(in.Data, &fields) != nil || fields["name"] == nil || in.Files == nil {
			return ProfileVersion{}, identity.ErrInvalid
		}
		expected, err = strconv.ParseInt(in.ExpectedRevision, 10, 64)
		if err != nil || expected < 0 || strconv.FormatInt(expected, 10) != in.ExpectedRevision {
			return ProfileVersion{}, identity.ErrInvalid
		}
	}
	var out ProfileVersion
	err = s.with(ctx, session, wid, func(tx Store) error {
		var kind, name string
		var revision int64
		if err := tx.LockProfile(ctx, wid, pid, &kind, &name, &revision); err != nil {
			if errors.Is(err, facts.ErrAbsent) {
				return identity.ErrNotFound
			}
			return err
		}
		data, err := decodeProfileData(in.Data, name)
		if err != nil {
			return err
		}
		payload, _ := json.Marshal(ProfileVersionInput{ExpectedRevision: in.ExpectedRevision, Data: data, Files: in.Files})
		operation := "profile.version:" + pid
		stored, err := readProfileReceipt(ctx, tx, session, wid, operation, key, payload)
		if err != nil {
			return err
		}
		if stored != nil {
			return json.Unmarshal(stored, &out)
		}
		if explicit && expected != revision {
			return identity.ErrConflict
		}
		var values ProfileData
		_ = json.Unmarshal(data, &values)
		if kind != "product" && values.PromotionEndsAt != nil {
			return identity.ErrInvalid
		}
		if values.BrandID != "" {
			var exists bool
			if err := tx.ProfileBrandExists(ctx, wid, values.BrandID, &exists); err != nil {
				return err
			}
			if !exists {
				return identity.ErrInvalid
			}
		}
		for _, id := range values.StoreIDs {
			var exists bool
			if err := tx.ProfileStoreExists(ctx, wid, id, &exists); err != nil {
				return err
			}
			if !exists {
				return identity.ErrInvalid
			}
		}
		seen := map[string]bool{}
		for _, file := range in.Files {
			validRole := (kind == "product" && file.Role == "image") || (kind == "store" && file.Role == "photo") || (kind == "brand" && (file.Role == "logo" || file.Role == "light_logo" || file.Role == "dark_logo"))
			if !validRole || !objectKey.MatchString(file.FileVersionID) || seen[file.Role+file.FileVersionID] {
				return identity.ErrInvalid
			}
			seen[file.Role+file.FileVersionID] = true
			var ready bool
			if err := tx.ReadyImage(ctx, wid, file.FileVersionID, &ready); err != nil {
				return err
			}
			if !ready {
				return identity.ErrConflict
			}
		}
		files := append([]ProfileFile{}, in.Files...)
		out = ProfileVersion{ID: identity.NewID(), ProfileID: pid, Revision: strconv.FormatInt(revision+1, 10), Data: data, Files: files, SchemaVersion: 2}
		if _, err := tx.InsertProfileVersion(ctx, out.ID, wid, pid, revision+1, data); err != nil {
			return err
		}
		for i, file := range files {
			if _, err := tx.InsertProfileFile(ctx, wid, out.ID, file.FileVersionID, file.Role, i); err != nil {
				return err
			}
		}
		if _, err := tx.AdvanceProfile(ctx, revision+1, values.Name, wid, pid); err != nil {
			return err
		}
		if err := assetAudit(ctx, tx, session, wid, out.ID, "profile_version_created"); err != nil {
			return err
		}
		return saveProfileReceipt(ctx, tx, session, wid, operation, key, payload, out)
	})
	return out, err
}

type ProfileFile = facts.ProfileFile

type ProfileData = facts.ProfileData

type Profile = facts.Profile

type ProfileVersion = facts.ProfileVersion

type ProfileSnapshot = facts.ProfileSnapshot
