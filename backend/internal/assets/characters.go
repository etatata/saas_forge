package assets

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

type CharacterInput struct {
	ExpectedRevision   string  `json:"expectedRevision,omitempty"`
	Name               string  `json:"name"`
	ImageFileVersionID string  `json:"imageFileVersionId"`
	VoiceFileVersionID *string `json:"voiceFileVersionId"`
}

func (in *CharacterInput) normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	n := utf8.RuneCountInString(in.Name)
	if n < 1 || n > 100 || strings.ContainsFunc(in.Name, unicode.IsControl) || !objectKey.MatchString(in.ImageFileVersionID) {
		return identity.ErrInvalid
	}
	if in.VoiceFileVersionID != nil && !objectKey.MatchString(*in.VoiceFileVersionID) {
		return identity.ErrInvalid
	}
	return nil
}

func readyMedia(ctx context.Context, tx Store, wid, fileVersion, kind string) error {
	var ok bool
	if err := tx.ReadyMedia(ctx, wid, fileVersion, kind, &ok); err != nil {
		return err
	}
	if !ok {
		return identity.ErrConflict
	}
	return nil
}

func (s *Service) writeCharacterVersion(ctx context.Context, tx Store, session identity.Session, wid, cid string, revision int64, in CharacterInput) (CharacterVersion, error) {
	if err := readyMedia(ctx, tx, wid, in.ImageFileVersionID, "image"); err != nil {
		return CharacterVersion{}, err
	}
	if in.VoiceFileVersionID != nil {
		if err := readyMedia(ctx, tx, wid, *in.VoiceFileVersionID, "audio"); err != nil {
			return CharacterVersion{}, err
		}
	}
	v := CharacterVersion{ID: identity.NewID(), Revision: strconv.FormatInt(revision, 10), Name: in.Name, ImageFileVersionID: in.ImageFileVersionID, VoiceFileVersionID: in.VoiceFileVersionID, CreatedAt: s.now().UTC().Truncate(time.Microsecond)}
	_, err := tx.InsertCharacterVersion(ctx, v.ID, wid, cid, revision, v.Name, v.ImageFileVersionID, v.VoiceFileVersionID, session.UserID, v.CreatedAt)
	return v, err
}

func (s *Service) CreateCharacter(ctx context.Context, session identity.Session, wid string, in CharacterInput, keys ...string) (Character, error) {
	in.ExpectedRevision = ""
	if err := in.normalize(); err != nil {
		return Character{}, err
	}
	key, err := profileReceiptKey(keys)
	if err != nil {
		return Character{}, err
	}
	payload, _ := json.Marshal(in)
	var out Character
	err = s.with(ctx, session, wid, func(tx Store) error {
		if replay, err := readProfileReceipt(ctx, tx, session, wid, "character.create", key, payload); err != nil || replay != nil {
			if err == nil {
				err = json.Unmarshal(replay, &out)
			}
			return err
		}
		cid := identity.NewID()
		now := s.now().UTC().Truncate(time.Microsecond)
		if _, err := tx.InsertCharacter(ctx, cid, wid, in.Name, session.UserID, now); err != nil {
			return err
		}
		if _, err := s.writeCharacterVersion(ctx, tx, session, wid, cid, 1, in); err != nil {
			return err
		}
		if err := assetAudit(ctx, tx, session, wid, cid, "character.create"); err != nil {
			return err
		}
		if out, err = s.loadCharacter(ctx, tx, wid, cid, false); err != nil {
			return err
		}
		return saveProfileReceipt(ctx, tx, session, wid, "character.create", key, payload, out)
	})
	return out, err
}

func (s *Service) UpdateCharacter(ctx context.Context, session identity.Session, wid, cid string, in CharacterInput, keys ...string) (Character, error) {
	if !objectKey.MatchString(cid) {
		return Character{}, identity.ErrInvalid
	}
	expected, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
	if err != nil || expected < 1 {
		return Character{}, identity.ErrInvalid
	}
	if err := in.normalize(); err != nil {
		return Character{}, err
	}
	key, err := profileReceiptKey(keys)
	if err != nil {
		return Character{}, err
	}
	payload, _ := json.Marshal(struct {
		ID string
		CharacterInput
	}{cid, in})
	var out Character
	err = s.with(ctx, session, wid, func(tx Store) error {
		if replay, err := readProfileReceipt(ctx, tx, session, wid, "character.update", key, payload); err != nil || replay != nil {
			if err == nil {
				err = json.Unmarshal(replay, &out)
			}
			return err
		}
		var current int64
		err := tx.LockCharacterRevision(ctx, wid, cid, &current)
		if errors.Is(err, facts.ErrAbsent) {
			return identity.ErrNotFound
		}
		if err != nil {
			return err
		}
		if current != expected {
			return identity.ErrConflict
		}
		if _, err := s.writeCharacterVersion(ctx, tx, session, wid, cid, current+1, in); err != nil {
			return err
		}
		if _, err := tx.AdvanceCharacter(ctx, wid, cid, in.Name, current+1, s.now().UTC()); err != nil {
			return err
		}
		if err := assetAudit(ctx, tx, session, wid, cid, "character.update"); err != nil {
			return err
		}
		if out, err = s.loadCharacter(ctx, tx, wid, cid, false); err != nil {
			return err
		}
		return saveProfileReceipt(ctx, tx, session, wid, "character.update", key, payload, out)
	})
	return out, err
}

func (s *Service) loadCharacter(ctx context.Context, tx Store, wid, cid string, licenses bool) (Character, error) {
	var c Character
	var voice *string
	err := tx.ReadCharacter(ctx, wid, cid, &c.ID, &c.Name, &c.Revision, &c.CurrentVersion.ID, &c.CurrentVersion.Revision, &c.CurrentVersion.Name, &c.CurrentVersion.ImageFileVersionID, &voice, &c.CurrentVersion.CreatedAt)
	if errors.Is(err, facts.ErrAbsent) {
		return c, identity.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	c.CurrentVersion.CreatedAt = c.CurrentVersion.CreatedAt.UTC()
	c.CurrentVersion.VoiceFileVersionID = voice
	c.Licenses = []License{}
	if licenses {
		c.Licenses, err = listLicenses(ctx, tx, wid, []LicenseSubject{{SubjectType: "character", SubjectID: cid}, {SubjectType: "voice", SubjectID: cid}}, s.now())
	}
	return c, err
}

func (s *Service) GetCharacter(ctx context.Context, session identity.Session, wid, cid string) (Character, error) {
	if !objectKey.MatchString(cid) {
		return Character{}, identity.ErrInvalid
	}
	var out Character
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = s.loadCharacter(ctx, tx, wid, cid, true)
		return err
	})
	return out, err
}

func (s *Service) ListCharacters(ctx context.Context, session identity.Session, wid, query, cursor string, limit int) (CharacterPage, error) {
	out := CharacterPage{Items: []Character{}}
	err := s.with(ctx, session, wid, func(tx Store) error {
		ids, next, err := profilePageIDs(ctx, tx, wid, "characters", "", query, cursor, limit)
		if err != nil {
			return err
		}
		out.NextCursor = next
		for _, id := range ids {
			c, err := s.loadCharacter(ctx, tx, wid, id, true)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, c)
		}
		return nil
	})
	return out, err
}

func (s *Service) CharacterFilePreview(ctx context.Context, session identity.Session, wid, cid, fid string) ([]byte, string, error) {
	if !objectKey.MatchString(cid) || !objectKey.MatchString(fid) {
		return nil, "", identity.ErrInvalid
	}
	var upload string
	err := s.with(ctx, session, wid, func(tx Store) error {
		var matches bool
		if err := tx.CharacterFileMatches(ctx, wid, cid, fid, &matches); err != nil {
			return err
		}
		if !matches {
			return identity.ErrNotFound
		}
		return tx.UploadForVersion(ctx, wid, fid, &upload)
	})
	if err != nil {
		return nil, "", err
	}
	return s.Preview(ctx, session, wid, upload, fid)
}

type CharacterVersion = facts.CharacterVersion

type Character = facts.Character

type CharacterPage = facts.CharacterPage
