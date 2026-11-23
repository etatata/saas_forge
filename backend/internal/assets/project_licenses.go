package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

// ProjectLicenses is the project's current license dependencies and its latest check.
// State is none, stale, blocked, unconfirmed or confirmed relative to the current inputs.

func validRequirement(r LicenseRequirement) bool {
	return len(r.Sources) == 0 && validLicenseSubject(r.SubjectType) && objectKey.MatchString(r.SubjectID) && r.Purpose == "marketing" && licenseRegion.MatchString(r.Region)
}

// projectRequirements returns the license requirements and the project's system
// asset references; the digest covers both so a new reference invalidates the latest check.
func projectRequirements(ctx context.Context, tx Store, wid, project string) ([]LicenseRequirement, []systemRef, string, error) {
	out, err := tx.LicenseRequirements(ctx, wid, project)
	if err != nil {
		return nil, nil, "", err
	}
	lines := []string{}
	for _, r := range out {
		lines = append(lines, strings.Join([]string{r.SubjectType, r.SubjectID, r.Purpose, r.Region}, ":"))
	}
	refs, err := tx.ProjectSystemRefs(ctx, wid, project)
	if err != nil {
		return nil, nil, "", err
	}
	for _, r := range refs {
		lines = append(lines, strings.Join([]string{"system_asset", r.AssetID, r.Purpose}, ":"))
	}
	sort.Strings(lines)
	digest := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return out, refs, hex.EncodeToString(digest[:]), nil
}

func evaluateRequirements(ctx context.Context, tx Store, wid string, reqs []LicenseRequirement, at time.Time) ([]LicenseItem, bool, error) {
	items := []LicenseItem{}
	passed := true
	for _, r := range reqs {
		item, err := evaluateLicense(ctx, tx, wid, r.SubjectType, r.SubjectID, r.Purpose, r.Region, at)
		if err != nil {
			return nil, false, err
		}
		passed = passed && item.Result == "valid"
		items = append(items, item)
	}
	return items, passed, nil
}

// evaluateDependencies evaluates license requirements followed by system asset references.
func evaluateDependencies(ctx context.Context, tx Store, wid string, reqs []LicenseRequirement, refs []systemRef, at time.Time) ([]LicenseItem, bool, error) {
	items, passed, err := evaluateRequirements(ctx, tx, wid, reqs, at)
	if err != nil {
		return nil, false, err
	}
	system, usable, err := evaluateSystemRefs(ctx, tx, refs, at)
	if err != nil {
		return nil, false, err
	}
	return append(items, system...), passed && usable, nil
}

func (s *Service) projectRevision(ctx context.Context, tx Store, wid, project string, lock bool) (int64, error) {
	if tx == nil {
		return 0, ErrUnavailable
	}
	_, revision, err := tx.LoadProject(ctx, wid, project, lock)
	return revision, err
}

func latestLicenseCheck(ctx context.Context, tx Store, wid, project string) (*ProjectLicenseCheck, error) {
	return tx.LatestLicenseCheck(ctx, wid, project)
}

// staleLicenseCheck reports whether the latest check was made against other inputs than revision and the current dependencies.
func staleLicenseCheck(ctx context.Context, tx Store, wid, project string, revision int64) (bool, error) {
	latest, err := latestLicenseCheck(ctx, tx, wid, project)
	if err != nil || latest == nil {
		return false, err
	}
	_, _, digest, err := projectRequirements(ctx, tx, wid, project)
	if err != nil {
		return false, err
	}
	return latest.ProjectRevision != strconv.FormatInt(revision, 10) || latest.RequirementsDigest != digest, nil
}

func loadProjectLicenses(ctx context.Context, tx Store, wid, project string, revision int64) (ProjectLicenses, error) {
	out := ProjectLicenses{ProjectID: project, ProjectRevision: strconv.FormatInt(revision, 10), State: "none"}
	var err error
	if out.Requirements, _, out.RequirementsDigest, err = projectRequirements(ctx, tx, wid, project); err != nil {
		return out, err
	}
	if out.LatestCheck, err = latestLicenseCheck(ctx, tx, wid, project); err != nil || out.LatestCheck == nil {
		return out, err
	}
	switch c := out.LatestCheck; {
	case c.ProjectRevision != out.ProjectRevision || c.RequirementsDigest != out.RequirementsDigest:
		out.State = "stale"
	case !c.Passed:
		out.State = "blocked"
	case c.ConfirmedAt == nil:
		out.State = "unconfirmed"
	default:
		out.State = "confirmed"
	}
	return out, nil
}

func (s *Service) GetProjectLicenses(ctx context.Context, session identity.Session, wid, project string) (ProjectLicenses, error) {
	if !objectKey.MatchString(project) {
		return ProjectLicenses{}, identity.ErrInvalid
	}
	var out ProjectLicenses
	err := s.with(ctx, session, wid, func(tx Store) error {
		revision, err := s.projectRevision(ctx, tx, wid, project, false)
		if err != nil {
			return err
		}
		out, err = loadProjectLicenses(ctx, tx, wid, project, revision)
		return err
	})
	return out, err
}

// expandRequirement adds the character's current voice so selecting a character never skips its voice license.
func (s *Service) expandRequirement(ctx context.Context, tx Store, wid string, r LicenseRequirement) ([]LicenseRequirement, error) {
	out := []LicenseRequirement{r}
	if r.SubjectType != "character" {
		return out, nil
	}
	character, err := s.loadCharacter(ctx, tx, wid, r.SubjectID, false)
	if errors.Is(err, identity.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if character.CurrentVersion.VoiceFileVersionID != nil {
		out = append(out, LicenseRequirement{SubjectType: "voice", SubjectID: r.SubjectID, Purpose: r.Purpose, Region: r.Region})
	}
	return out, nil
}

func (s *Service) AddProjectLicenseRequirement(ctx context.Context, session identity.Session, wid, project string, r LicenseRequirement) (ProjectLicenses, error) {
	if !objectKey.MatchString(project) || !validRequirement(r) {
		return ProjectLicenses{}, identity.ErrInvalid
	}
	var out ProjectLicenses
	err := s.with(ctx, session, wid, func(tx Store) error {
		revision, err := s.projectRevision(ctx, tx, wid, project, true)
		if err != nil {
			return err
		}
		reqs, err := s.expandRequirement(ctx, tx, wid, r)
		if err != nil {
			return err
		}
		items, passed, err := evaluateRequirements(ctx, tx, wid, reqs, s.now())
		if err != nil {
			return err
		}
		if !passed {
			return &LicenseBlockedError{Items: items}
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		for _, q := range reqs {
			if _, err := tx.InsertRequirement(ctx, wid, project, q.SubjectType, q.SubjectID, q.Purpose, q.Region, session.UserID, now); err != nil {
				return err
			}
		}
		if err := assetAudit(ctx, tx, session, wid, project, "project.license_requirement.add"); err != nil {
			return err
		}
		out, err = loadProjectLicenses(ctx, tx, wid, project, revision)
		return err
	})
	return out, err
}

func (s *Service) RemoveProjectLicenseRequirement(ctx context.Context, session identity.Session, wid, project string, r LicenseRequirement) (ProjectLicenses, error) {
	if !objectKey.MatchString(project) || !validRequirement(r) {
		return ProjectLicenses{}, identity.ErrInvalid
	}
	var out ProjectLicenses
	err := s.with(ctx, session, wid, func(tx Store) error {
		revision, err := s.projectRevision(ctx, tx, wid, project, true)
		if err != nil {
			return err
		}
		types := []string{r.SubjectType}
		if r.SubjectType == "character" {
			types = append(types, "voice")
		}
		result, err := tx.DeleteRequirement(ctx, wid, project, types, r.SubjectID, r.Purpose, r.Region)
		if err != nil {
			return err
		}
		if result == 0 {
			return identity.ErrNotFound
		}
		if err := assetAudit(ctx, tx, session, wid, project, "project.license_requirement.remove"); err != nil {
			return err
		}
		out, err = loadProjectLicenses(ctx, tx, wid, project, revision)
		return err
	})
	return out, err
}

func (s *Service) RunProjectLicenseCheck(ctx context.Context, session identity.Session, wid, project, expectedRevision string) (ProjectLicenseCheck, error) {
	expected, err := strconv.ParseInt(expectedRevision, 10, 64)
	if !objectKey.MatchString(project) || err != nil || expected < 0 {
		return ProjectLicenseCheck{}, identity.ErrInvalid
	}
	var out ProjectLicenseCheck
	err = s.with(ctx, session, wid, func(tx Store) error {
		revision, err := s.projectRevision(ctx, tx, wid, project, true)
		if err != nil {
			return err
		}
		if revision != expected {
			return identity.ErrConflict
		}
		reqs, refs, digest, err := projectRequirements(ctx, tx, wid, project)
		if err != nil {
			return err
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		items, passed, err := evaluateDependencies(ctx, tx, wid, reqs, refs, now)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return err
		}
		out = ProjectLicenseCheck{ID: identity.NewID(), ProjectRevision: strconv.FormatInt(revision, 10), RequirementsDigest: digest, Passed: passed, Items: items, CheckedAt: now}
		if _, err := tx.InsertLicenseCheck(ctx, out.ID, wid, project, revision, digest, passed, raw, session.UserID, now); err != nil {
			return err
		}
		return assetAudit(ctx, tx, session, wid, out.ID, "project.license_check")
	})
	return out, err
}

func (s *Service) ConfirmProjectLicenseCheck(ctx context.Context, session identity.Session, wid, project, checkID, expectedRevision string) (ProjectLicenseCheck, error) {
	expected, err := strconv.ParseInt(expectedRevision, 10, 64)
	if !objectKey.MatchString(project) || !objectKey.MatchString(checkID) || err != nil || expected < 0 {
		return ProjectLicenseCheck{}, identity.ErrInvalid
	}
	var out ProjectLicenseCheck
	err = s.with(ctx, session, wid, func(tx Store) error {
		revision, err := s.projectRevision(ctx, tx, wid, project, true)
		if err != nil {
			return err
		}
		check, err := tx.LicenseCheck(ctx, wid, project, checkID)
		if errors.Is(err, facts.ErrAbsent) {
			return identity.ErrNotFound
		}
		if err != nil {
			return err
		}
		reqs, refs, digest, err := projectRequirements(ctx, tx, wid, project)
		if err != nil {
			return err
		}
		current := strconv.FormatInt(revision, 10)
		if revision != expected || check.ProjectRevision != current || check.RequirementsDigest != digest || !check.Passed {
			return identity.ErrConflict
		}
		if check.ConfirmedAt != nil {
			out = check
			return nil
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		items, passed, err := evaluateDependencies(ctx, tx, wid, reqs, refs, now)
		if err != nil {
			return err
		}
		if !passed {
			return &LicenseBlockedError{Items: items}
		}
		if _, err := tx.InsertLicenseConfirmation(ctx, wid, checkID, session.UserID, now); err != nil {
			return err
		}
		check.ConfirmedAt = &now
		out = check
		return assetAudit(ctx, tx, session, wid, checkID, "project.license_check.confirm")
	})
	return out, err
}

// RequireProjectLicenses is the single license gate for generation submission and retry.
// It runs inside the caller's transaction, after the caller has locked the project row,
// and also rejects system asset references that are archived, closed or no longer usable.
func (s *Service) RequireProjectLicenses(ctx context.Context, tx Store, wid, project string, at time.Time) error {
	revision, err := s.projectRevision(ctx, tx, wid, project, false)
	if err != nil {
		return err
	}
	reqs, refs, digest, err := projectRequirements(ctx, tx, wid, project)
	if err != nil || (len(reqs) == 0 && len(refs) == 0) {
		return err
	}
	var confirmed bool
	if err := tx.HasConfirmedCheck(ctx, wid, project, revision, digest, &confirmed); err != nil {
		return err
	}
	if !confirmed {
		return ErrLicenseCheckRequired
	}
	items, passed, err := evaluateDependencies(ctx, tx, wid, reqs, refs, at)
	if err != nil {
		return err
	}
	if !passed {
		return &LicenseBlockedError{Items: items}
	}
	return nil
}

type LicenseRequirement = facts.LicenseRequirement

type ProjectLicenseCheck = facts.ProjectLicenseCheck

type ProjectLicenses = facts.ProjectLicenses
