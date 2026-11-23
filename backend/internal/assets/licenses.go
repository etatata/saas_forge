package assets

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

type LicenseInput struct {
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	RightsBasis string `json:"rightsBasis"`
	Purpose     string `json:"purpose"`
	Scope       string `json:"scope"`
	Region      string `json:"region"`
	StartsAt    string `json:"startsAt"`
	ExpiresAt   string `json:"expiresAt"`
	EvidenceRef string `json:"evidenceRef"`
}

// LicenseSubject names one link of a derivation chain.

// LicenseItem is the evaluation of one licensed dependency at one instant.

// LicenseBlockedError reports dependencies that fail the current license policy.
type LicenseBlockedError struct{ Items []LicenseItem }

func (e *LicenseBlockedError) Error() string        { return "license blocked" }
func (e *LicenseBlockedError) Is(target error) bool { return target == identity.ErrConflict }

// ErrLicenseCheckRequired means no confirmed license check covers the current project inputs.
var ErrLicenseCheckRequired = errors.New("license check required")

const maxLicenseChain = 8

var licenseRegion = regexp.MustCompile(`^[A-Z]{2}$`)

func validLicenseSubject(t string) bool { return t == "character" || t == "voice" || t == "file" }

func licenseState(status string, rights, scope *string, evidence string, starts, expires, at time.Time) string {
	switch {
	case status == "revoked":
		return "revoked"
	case rights == nil || scope == nil || strings.TrimSpace(evidence) == "":
		return "incomplete"
	case at.Before(starts):
		return "not_started"
	case !at.Before(expires):
		return "expired"
	}
	return "valid"
}

func (in LicenseInput) parse() (time.Time, time.Time, error) {
	starts, e1 := time.Parse(time.RFC3339, in.StartsAt)
	expires, e2 := time.Parse(time.RFC3339, in.ExpiresAt)
	evidence := strings.TrimSpace(in.EvidenceRef)
	if e1 != nil || e2 != nil || !expires.After(starts) || !validLicenseSubject(in.SubjectType) || !objectKey.MatchString(in.SubjectID) ||
		(in.RightsBasis != "self_owned" && in.RightsBasis != "synthetic") || in.Purpose != "marketing" || in.Scope != "workspace" ||
		!licenseRegion.MatchString(in.Region) || evidence == "" || utf8.RuneCountInString(evidence) > 255 || strings.ContainsFunc(evidence, unicode.IsControl) {
		return time.Time{}, time.Time{}, identity.ErrInvalid
	}
	return starts.UTC(), expires.UTC(), nil
}

// evaluateLicense applies the current policy to a subject; derived subjects pass only when every source passes.
func evaluateLicense(ctx context.Context, tx Store, wid, subjectType, subjectID, purpose, region string, at time.Time) (LicenseItem, error) {
	item := LicenseItem{SubjectType: subjectType, SubjectID: subjectID, Purpose: purpose, Region: region, Via: []LicenseSubject{}}
	result, license, via, err := evaluateSubject(ctx, tx, wid, subjectType, subjectID, purpose, region, at, 0)
	item.Result, item.LicenseID, item.Via = result, license, via
	return item, err
}

func evaluateSubject(ctx context.Context, tx Store, wid, subjectType, subjectID, purpose, region string, at time.Time, depth int) (string, *string, []LicenseSubject, error) {
	if depth > maxLicenseChain {
		return "chain_too_deep", nil, []LicenseSubject{}, nil
	}
	exists, err := tx.LicenseSubjectExists(ctx, wid, subjectType, subjectID)
	if err != nil || !exists {
		return "subject_missing", nil, []LicenseSubject{}, err
	}
	parents, err := tx.LicenseParents(ctx, wid, subjectType, subjectID)
	if err != nil {
		return "", nil, nil, err
	}
	if len(parents) > 0 {
		for _, p := range parents {
			result, license, via, err := evaluateSubject(ctx, tx, wid, p.SubjectType, p.SubjectID, purpose, region, at, depth+1)
			if err != nil {
				return "", nil, nil, err
			}
			if result != "valid" {
				return result, license, append([]LicenseSubject{p}, via...), nil
			}
		}
		return "valid", nil, []LicenseSubject{}, nil
	}
	licenses, err := tx.SubjectLicenses(ctx, wid, subjectType, subjectID, 0)
	if err != nil {
		return "", nil, nil, err
	}
	var failure string
	var failed *string
	outOfScope := false
	for _, l := range licenses {
		id, status, evidence, p, r := l.ID, l.Status, l.EvidenceRef, l.Purpose, l.Region
		rights, scope := l.RightsBasis, l.Scope
		starts, expires := l.StartsAt, l.ExpiresAt
		if p != purpose || r != region {
			outOfScope = true
			continue
		}
		state := licenseState(status, rights, scope, evidence, starts, expires, at)
		if state == "valid" {
			return "valid", &id, []LicenseSubject{}, nil
		}
		if failed == nil {
			license := id
			failure, failed = state, &license
		}
	}
	switch {
	case failed != nil:
		return failure, failed, []LicenseSubject{}, nil
	case outOfScope:
		return "out_of_scope", nil, []LicenseSubject{}, nil
	}
	return "missing", nil, []LicenseSubject{}, nil
}

// RecordLicenseDerivation makes a derived file inherit every license of its source.
// Generation outputs and work-to-material conversion call it inside their own transaction.
func RecordLicenseDerivation(ctx context.Context, tx Store, wid, childID string, parent LicenseSubject, at time.Time) error {
	if !objectKey.MatchString(childID) || !objectKey.MatchString(parent.SubjectID) || !validLicenseSubject(parent.SubjectType) {
		return identity.ErrInvalid
	}
	var cycle bool
	err := tx.HasDerivationCycle(ctx, wid, parent.SubjectType, parent.SubjectID, maxLicenseChain, childID, &cycle)
	if err != nil {
		return err
	}
	if cycle {
		return identity.ErrConflict
	}
	for _, s := range []LicenseSubject{{SubjectType: "file", SubjectID: childID}, parent} {
		ok, err := tx.LicenseSubjectExists(ctx, wid, s.SubjectType, s.SubjectID)
		if err != nil {
			return err
		}
		if !ok {
			return identity.ErrNotFound
		}
	}
	var licensed bool
	if err := tx.HasFileLicense(ctx, wid, childID, &licensed); err != nil {
		return err
	}
	if licensed {
		return identity.ErrConflict
	}
	_, err = tx.InsertDerivation(ctx, wid, childID, parent.SubjectType, parent.SubjectID, at)
	return err
}

func listLicenses(ctx context.Context, tx Store, wid string, subjects []LicenseSubject, at time.Time) ([]License, error) {
	out := []License{}
	for _, subject := range subjects {
		ls, err := tx.SubjectLicenses(ctx, wid, subject.SubjectType, subject.SubjectID, 100)
		if err != nil {
			return nil, err
		}
		for _, l := range ls {
			l.State = licenseState(l.Status, l.RightsBasis, l.Scope, l.EvidenceRef, l.StartsAt, l.ExpiresAt, at)
			out = append(out, l)
		}
	}
	return out, nil
}
func (s *Service) CreateLicense(ctx context.Context, session identity.Session, wid string, in LicenseInput, keys ...string) (License, error) {
	starts, expires, err := in.parse()
	if err != nil {
		return License{}, err
	}
	key, err := profileReceiptKey(keys)
	if err != nil {
		return License{}, err
	}
	in.EvidenceRef = strings.TrimSpace(in.EvidenceRef)
	payload, _ := json.Marshal(in)
	var out License
	err = s.with(ctx, session, wid, func(tx Store) error {
		if replay, err := readProfileReceipt(ctx, tx, session, wid, "license.create", key, payload); err != nil || replay != nil {
			if err == nil {
				err = json.Unmarshal(replay, &out)
			}
			return err
		}
		exists, err := tx.LicenseSubjectExists(ctx, wid, in.SubjectType, in.SubjectID)
		if err != nil {
			return err
		}
		if !exists {
			return identity.ErrNotFound
		}
		// Derived subjects inherit their sources' licenses and take none of their own.
		if parents, err := tx.LicenseParents(ctx, wid, in.SubjectType, in.SubjectID); err != nil || len(parents) > 0 {
			if err == nil {
				err = identity.ErrConflict
			}
			return err
		}
		id := identity.NewID()
		now := s.now().UTC().Truncate(time.Microsecond)
		if out, err = tx.InsertLicense(ctx, id, wid, in.SubjectType, in.SubjectID, in.RightsBasis, in.Purpose, in.Scope, in.Region, starts, expires, in.EvidenceRef, session.UserID, now); err != nil {
			return err
		}
		out.State = licenseState(out.Status, out.RightsBasis, out.Scope, out.EvidenceRef, out.StartsAt, out.ExpiresAt, s.now())
		if err := assetAudit(ctx, tx, session, wid, id, "license.create"); err != nil {
			return err
		}
		return saveProfileReceipt(ctx, tx, session, wid, "license.create", key, payload, out)
	})
	return out, err
}

func (s *Service) ListLicenses(ctx context.Context, session identity.Session, wid, subjectType, subjectID string) ([]License, error) {
	if !validLicenseSubject(subjectType) || !objectKey.MatchString(subjectID) {
		return nil, identity.ErrInvalid
	}
	var out []License
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = listLicenses(ctx, tx, wid, []LicenseSubject{{SubjectType: subjectType, SubjectID: subjectID}}, s.now())
		return err
	})
	return out, err
}

func (s *Service) RevokeLicense(ctx context.Context, session identity.Session, wid, licenseID string) error {
	if !objectKey.MatchString(licenseID) {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(tx Store) error {
		result, err := tx.RevokeLicense(ctx, wid, licenseID, s.now().UTC(), session.UserID)
		if err != nil {
			return err
		}
		count := result
		if count == 0 {
			var exists bool
			if err := tx.LicenseExists(ctx, wid, licenseID, &exists); err != nil {
				return err
			}
			if exists {
				return nil
			}
			return identity.ErrNotFound
		}
		return assetAudit(ctx, tx, session, wid, licenseID, "license.revoke")
	})
}

// CheckLicense evaluates one license record without implying a project-level check.
func (s *Service) CheckLicense(ctx context.Context, session identity.Session, wid, licenseID, purpose, region string, at time.Time) error {
	if !objectKey.MatchString(licenseID) || strings.TrimSpace(purpose) == "" || strings.TrimSpace(region) == "" {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(tx Store) error {
		l, err := tx.ReadLicense(ctx, wid, licenseID)
		l.State = licenseState(l.Status, l.RightsBasis, l.Scope, l.EvidenceRef, l.StartsAt, l.ExpiresAt, at)
		if errors.Is(err, facts.ErrAbsent) {
			return identity.ErrNotFound
		}
		if err != nil {
			return err
		}
		if l.State != "valid" || l.Purpose != purpose || l.Region != region {
			return identity.ErrForbidden
		}
		return nil
	})
}

type License = facts.License

type LicenseSubject = facts.LicenseSubject

type LicenseItem = facts.LicenseItem
