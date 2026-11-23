package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"

	"dianying.local/backend/internal/assets/facts"

	"dianying.local/backend/internal/identity"
)

type ProfileProject struct {
	ID                    string            `json:"id"`
	Name                  string            `json:"name"`
	Revision              string            `json:"revision"`
	ConfirmationRequired  bool              `json:"confirmationRequired"`
	RequiredConfirmations []string          `json:"requiredConfirmations"`
	Selections            []ProfileSnapshot `json:"selections"`
	QuoteReview           facts.QuoteReview `json:"quoteReview"`
}
type ProfileAdoptionInput struct {
	ProjectRef              string `json:"projectRef"`
	ProfileID               string `json:"profileId"`
	ProfileVersionID        string `json:"profileVersionId"`
	ExpectedProjectRevision string `json:"expectedProjectRevision"`
	PreviousSnapshotID      string `json:"previousSnapshotId"`
	ConfirmChanges          bool   `json:"confirmChanges"`
}
type ProfileFieldChange struct {
	Field  string          `json:"field"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
}
type ProfileAdoptionPreview struct {
	ProjectRevision       string               `json:"projectRevision"`
	PreviousSnapshotID    string               `json:"previousSnapshotId"`
	Target                ProfileVersion       `json:"target"`
	Previous              *ProfileSnapshot     `json:"previous"`
	Fields                []ProfileFieldChange `json:"fields"`
	FilesChanged          bool                 `json:"filesChanged"`
	RequiredConfirmations []string             `json:"requiredConfirmations"`
	QuoteReview           facts.QuoteReview    `json:"quoteReview"`
}

func (s *Service) staleConfirmations(ctx context.Context, tx Store, wid, project string, revision int64) ([]string, error) {
	out := []string{}
	if tx == nil {
		return nil, ErrUnavailable
	}
	stale, err := tx.StaleStoryboard(ctx, wid, project, revision)
	if err != nil {
		return nil, err
	}
	if stale {
		out = append(out, "storyboard")
	}
	stale, err = staleLicenseCheck(ctx, tx, wid, project, revision)
	if err != nil {
		return nil, err
	}
	if stale {
		out = append(out, "licenses")
	}
	return out, nil
}
func (s *Service) loadProfileProject(ctx context.Context, tx Store, wid, id string, lock bool) (ProfileProject, error) {
	out := ProfileProject{ID: id, Selections: []ProfileSnapshot{}}
	if tx == nil {
		return out, ErrUnavailable
	}
	name, revision, err := tx.LoadProject(ctx, wid, id, true)
	if err != nil {
		return out, err
	}
	out.Name = name
	out.Revision = strconv.FormatInt(revision, 10)
	out.RequiredConfirmations, err = s.staleConfirmations(ctx, tx, wid, id, revision)
	if err != nil {
		return out, err
	}
	out.QuoteReview, err = s.projectQuoteReview(ctx, tx, wid, id, revision)
	if err != nil {
		return out, err
	}
	out.RequiredConfirmations = appendQuoteConfirmation(out.RequiredConfirmations, out.QuoteReview)
	out.ConfirmationRequired = len(out.RequiredConfirmations) > 0
	return out, err
}

func (s *Service) GetSnapshot(ctx context.Context, session identity.Session, wid, id string) (ProfileSnapshot, error) {
	if !objectKey.MatchString(id) {
		return ProfileSnapshot{}, identity.ErrInvalid
	}
	var out ProfileSnapshot
	err := s.with(ctx, session, wid, func(tx Store) error { var err error; out, err = tx.LoadProfileSnapshot(ctx, wid, id); return err })
	return out, err
}
func (s *Service) CreateProfileProject(ctx context.Context, session identity.Session, wid, name, key string) (ProfileProject, error) {
	var out ProfileProject
	err := s.with(ctx, session, wid, func(tx Store) error {
		if tx == nil {
			return ErrUnavailable
		}
		id, created, err := tx.CreateProject(ctx, wid, session.UserID, name, key)
		if err != nil {
			return err
		}
		if created {
			if err := assetAudit(ctx, tx, session, wid, id, "project_created"); err != nil {
				return err
			}
		}
		out, err = s.loadProfileProject(ctx, tx, wid, id, false)
		return err
	})
	return out, err
}
func (s *Service) GetProfileProject(ctx context.Context, session identity.Session, wid, id string) (ProfileProject, error) {
	if !objectKey.MatchString(id) {
		return ProfileProject{}, identity.ErrInvalid
	}
	var out ProfileProject
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = s.loadProfileProject(ctx, tx, wid, id, false)
		if err != nil {
			return err
		}
		ids, err := tx.SelectionIDs(ctx, wid, id)
		if err != nil {
			return err
		}
		for _, sid := range ids {
			snap, err := tx.LoadProfileSnapshot(ctx, wid, sid)
			if err != nil {
				return err
			}
			out.Selections = append(out.Selections, snap)
		}
		return nil
	})
	return out, err
}
func currentProfileSelection(ctx context.Context, tx Store, wid, project, pid string) (*ProfileSnapshot, error) {
	var id string
	err := tx.CurrentSelection(ctx, wid, project, pid, &id)
	if errors.Is(err, facts.ErrAbsent) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	snap, err := tx.LoadProfileSnapshot(ctx, wid, id)
	return &snap, err
}
func profileChanges(previous *ProfileSnapshot, target ProfileVersion) []ProfileFieldChange {
	before := map[string]json.RawMessage{}
	after := map[string]json.RawMessage{}
	if previous != nil {
		_ = json.Unmarshal(previous.Data, &before)
	}
	_ = json.Unmarshal(target.Data, &after)
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	sorted := []string{}
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	changes := []ProfileFieldChange{}
	for _, key := range sorted {
		if !reflect.DeepEqual(before[key], after[key]) {
			changes = append(changes, ProfileFieldChange{Field: key, Before: before[key], After: after[key]})
		}
	}
	return changes
}
func (s *Service) PreviewProfileAdoption(ctx context.Context, session identity.Session, wid, project, pid, vid string) (ProfileAdoptionPreview, error) {
	var out ProfileAdoptionPreview
	if !objectKey.MatchString(project) || !objectKey.MatchString(pid) || !objectKey.MatchString(vid) {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		p, err := s.loadProfileProject(ctx, tx, wid, project, false)
		if err != nil {
			return err
		}
		target, err := tx.LoadProfileVersion(ctx, wid, pid, vid)
		if err != nil {
			return err
		}
		if target.SchemaVersion != 2 {
			return identity.ErrConflict
		}
		previous, err := currentProfileSelection(ctx, tx, wid, project, pid)
		if err != nil {
			return err
		}
		revision, err := strconv.ParseInt(p.Revision, 10, 64)
		if err != nil {
			return err
		}
		affected, err := s.staleConfirmations(ctx, tx, wid, project, revision+1)
		if err != nil {
			return err
		}
		review, err := s.projectQuoteReview(ctx, tx, wid, project, revision+1)
		if err != nil {
			return err
		}
		affected = appendQuoteConfirmation(affected, review)
		out = ProfileAdoptionPreview{QuoteReview: review, ProjectRevision: p.Revision, Target: target, Previous: previous, Fields: profileChanges(previous, target), RequiredConfirmations: affected}
		if previous != nil {
			out.PreviousSnapshotID = previous.ID
			out.FilesChanged = !reflect.DeepEqual(previous.Files, target.Files)
		} else {
			out.FilesChanged = len(target.Files) > 0
		}
		return nil
	})
	return out, err
}
func (s *Service) AdoptProfileVersion(ctx context.Context, session identity.Session, wid string, in ProfileAdoptionInput, keys ...string) (ProfileSnapshot, error) {
	var out ProfileSnapshot
	key, keyErr := profileReceiptKey(keys)
	if keyErr != nil {
		return out, keyErr
	}
	payload, _ := json.Marshal(in)
	if len(keys) == 0 {
		digest := sha256.Sum256(payload)
		key = "internal:" + hex.EncodeToString(digest[:])
	}
	if !in.ConfirmChanges {
		return out, identity.ErrInvalid
	}
	expected, err := strconv.ParseInt(in.ExpectedProjectRevision, 10, 64)
	if err != nil || expected < 0 || strconv.FormatInt(expected, 10) != in.ExpectedProjectRevision || !objectKey.MatchString(in.ProjectRef) || !objectKey.MatchString(in.ProfileID) || !objectKey.MatchString(in.ProfileVersionID) || (in.PreviousSnapshotID != "" && !objectKey.MatchString(in.PreviousSnapshotID)) {
		return out, identity.ErrInvalid
	}
	if !s.enabled() {
		return out, ErrUnavailable
	}
	err = s.with(ctx, session, wid, func(tx Store) error {
		return tx.AdoptProject(ctx, wid, in.ProjectRef, func(revision int64) (bool, error) {
			stored, err := readProfileReceipt(ctx, tx, session, wid, "profile.adopt", key, payload)
			if err != nil {
				return false, err
			}
			if stored != nil {
				return false, json.Unmarshal(stored, &out)
			}
			target, err := tx.LoadProfileVersion(ctx, wid, in.ProfileID, in.ProfileVersionID)
			if err != nil {
				return false, err
			}
			if target.SchemaVersion != 2 {
				return false, identity.ErrConflict
			}
			previous, err := currentProfileSelection(ctx, tx, wid, in.ProjectRef, in.ProfileID)
			if err != nil {
				return false, err
			}
			if expected != revision {
				return false, identity.ErrConflict
			}
			if previous != nil {
				if previous.ID != in.PreviousSnapshotID || previous.ProfileVersionID == target.ID {
					return false, identity.ErrConflict
				}
			} else if in.PreviousSnapshotID != "" {
				return false, identity.ErrConflict
			}
			// Recheck current file readiness even for a historical target version.
			for _, file := range target.Files {
				var ready bool
				if err := tx.ReadyImage(ctx, wid, file.FileVersionID, &ready); err != nil {
					return false, err
				}
				if !ready {
					return false, identity.ErrConflict
				}
			}
			id := identity.NewID()
			next := revision + 1
			if _, err := tx.InsertSnapshot(ctx, id, wid, in.ProjectRef, next, in.ProfileID, target.ID, []byte(target.Data)); err != nil {
				return false, err
			}
			if _, err := tx.SelectSnapshot(ctx, wid, in.ProjectRef, in.ProfileID, id); err != nil {
				return false, err
			}
			if err := assetAudit(ctx, tx, session, wid, id, "profile_adopted"); err != nil {
				return false, err
			}
			out, err = tx.LoadProfileSnapshot(ctx, wid, id)
			if err != nil {
				return false, err
			}
			return true, saveProfileReceipt(ctx, tx, session, wid, "profile.adopt", key, payload, out)
		})
	})
	return out, err
}

// Initial snapshot callers cannot silently replace an existing selection.
func (s *Service) SnapshotProfile(ctx context.Context, session identity.Session, wid, project, pid, vid string) (ProfileSnapshot, error) {
	if !objectKey.MatchString(project) {
		return ProfileSnapshot{}, identity.ErrInvalid
	}
	p, err := s.GetProfileProject(ctx, session, wid, project)
	if err != nil {
		return ProfileSnapshot{}, err
	}
	return s.AdoptProfileVersion(ctx, session, wid, ProfileAdoptionInput{ProjectRef: project, ProfileID: pid, ProfileVersionID: vid, ExpectedProjectRevision: p.Revision, ConfirmChanges: true})
}

func (s *Service) projectQuoteReview(ctx context.Context, tx Store, wid, project string, revision int64) (facts.QuoteReview, error) {
	clock := s.quoteReviewClock
	if clock == nil {
		clock = s.now
	}
	return tx.ReviewProjectQuotes(ctx, wid, project, revision, clock().UTC())
}
func appendQuoteConfirmation(out []string, review facts.QuoteReview) []string {
	for _, scope := range review.Scopes {
		for _, reason := range scope.Reasons {
			if reason == "project_revision" {
				return append(out, "quote")
			}
		}
	}
	return out
}
