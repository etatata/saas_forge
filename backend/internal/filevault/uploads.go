package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/filevault/storage"
	"dianying.local/backend/internal/kernel"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Record struct {
	Upload
	ExpectedSHA  string `json:"-"`
	ExpectedSize int64  `json:"-"`
	ContentType  string
	StagingKey   string     `json:"-"`
	Token        string     `json:"-"`
	LeaseUntil   *time.Time `json:"-"`
}

func (s *Service) enabled() bool {
	return s != nil && s.hooks.Within != nil && s.store != nil && s.validator != nil
}
func (s *Service) with(ctx context.Context, session kernel.Actor, wid string, fn func(UploadStore) error) error {
	if !s.enabled() {
		return ErrUnavailable
	}
	return s.hooks.Within(ctx, session, wid, fn)
}
func (s *Service) audit(ctx context.Context, store UploadStore, actor kernel.Actor, wid, id, action string) error {
	return store.Audit(ctx, actor, wid, id, action)
}
func (s *Service) Create(ctx context.Context, session kernel.Actor, wid string, input Input, key string) (Upload, error) {
	input.Name = strings.TrimSpace(input.Name)
	allowed := input.ContentType == "image/png" || input.ContentType == "image/jpeg" || input.ContentType == "audio/wav" || input.ContentType == "video/mp4"
	if !utf8.ValidString(input.Name) || utf8.RuneCountInString(input.Name) < 1 || utf8.RuneCountInString(input.Name) > 255 || strings.ContainsFunc(input.Name, unicode.IsControl) || strings.ContainsAny(input.Name, "/\\") || !allowed || input.ByteSize < 1 || input.ByteSize > MaxBytes || !digestPattern.MatchString(input.SHA256) || strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsFunc(key, unicode.IsControl) {
		return Upload{}, kernel.ErrInvalid
	}
	payload, _ := json.Marshal(input)
	sum := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(sum[:])
	var out Upload
	e := s.with(ctx, session, wid, func(store UploadStore) error {
		id, hash, found, e := store.FindUpload(ctx, wid, session.UserID, key)
		if e != nil {
			return e
		}
		if found {
			if hash != fingerprint {
				return kernel.ErrConflict
			}
			r, e := store.LockUpload(ctx, session.UserID, wid, id)
			out = r.Upload
			return e
		}
		if e = store.RequireUnrestricted(ctx, wid); e != nil {
			return e
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		id = kernel.NewID()
		file, version := kernel.NewID(), kernel.NewID()
		if e = store.InsertUpload(ctx, UploadCreation{ID: id, WorkspaceID: wid, UserID: session.UserID, FileID: file, VersionID: version, Key: key, Fingerprint: fingerprint, Input: input, CreatedAt: now, ExpiresAt: now.Add(30 * time.Minute)}); e != nil {
			return e
		}
		if e = s.audit(ctx, store, session, wid, id, "asset_upload_created"); e != nil {
			return e
		}
		r, e := store.LockUpload(ctx, session.UserID, wid, id)
		out = r.Upload
		return e
	})
	return out, e
}
func (s *Service) Get(ctx context.Context, session kernel.Actor, wid, id string) (Upload, error) {
	var r Record
	e := s.with(ctx, session, wid, func(store UploadStore) error { var e error; r, e = store.LockUpload(ctx, "", wid, id); return e })
	return r.Upload, e
}
func (s *Service) acquire() bool {
	select {
	case s.slots <- struct{}{}:
		return true
	default:
		return false
	}
}
func (s *Service) Put(ctx context.Context, session kernel.Actor, wid, id string, input io.Reader) (Upload, error) {
	if !s.enabled() || !s.acquire() {
		return Upload{}, ErrUnavailable
	}
	defer func() { <-s.slots }()
	var r Record
	e := s.with(ctx, session, wid, func(store UploadStore) error {
		var e error
		r, e = store.LockUpload(ctx, session.UserID, wid, id)
		return e
	})
	if e != nil {
		return Upload{}, e
	}
	if (r.State != "awaiting_upload" && r.State != "uploaded" && r.State != "rejected") || !r.ExpiresAt.After(s.now()) {
		return Upload{}, kernel.ErrConflict
	}
	raw, e := io.ReadAll(io.LimitReader(input, MaxBytes+1))
	if e != nil {
		return Upload{}, kernel.ErrInvalid
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != r.ExpectedSize || hex.EncodeToString(sum[:]) != r.ExpectedSHA {
		return Upload{}, kernel.ErrInvalid
	}
	key := kernel.NewID()
	// Storage I/O must not hold the workspace or upload row locks. The
	// publication transaction below rechecks authorization and session state.
	if _, _, e = s.store.Write(key, bytes.NewReader(raw)); e != nil {
		return Upload{}, e
	}
	var out Upload
	e = s.with(ctx, session, wid, func(store UploadStore) error {
		current, e := store.LockUpload(ctx, session.UserID, wid, id)
		if e != nil {
			return e
		}
		if (current.State != "awaiting_upload" && current.State != "uploaded" && current.State != "rejected") || !current.ExpiresAt.After(s.now()) {
			return kernel.ErrConflict
		}
		if e = store.ReceiveUpload(ctx, id, key); e != nil {
			return e
		}
		if e = s.audit(ctx, store, session, wid, id, "asset_upload_received"); e != nil {
			return e
		}
		current, e = store.LockUpload(ctx, session.UserID, wid, id)
		out = current.Upload
		return e
	})
	return out, e
}
func (s *Service) Complete(ctx context.Context, session kernel.Actor, wid, id string) (Upload, error) {
	if !s.enabled() || !s.acquire() {
		return Upload{}, ErrUnavailable
	}
	defer func() { <-s.slots }()
	var r Record
	terminal := false
	token := kernel.NewID()
	e := s.with(ctx, session, wid, func(store UploadStore) error {
		var e error
		r, e = store.LockUpload(ctx, session.UserID, wid, id)
		if e != nil {
			return e
		}
		if r.State == "ready" {
			terminal = true
			return nil
		}
		leaseExpired := r.State == "validating" && (r.LeaseUntil == nil || !r.LeaseUntil.After(s.now()))
		if !r.ExpiresAt.After(s.now()) || ((r.State != "uploaded" && r.State != "rejected") && !leaseExpired) || (r.State == "validating" && r.LeaseUntil != nil && r.LeaseUntil.After(s.now())) {
			return kernel.ErrConflict
		}
		if r.State == "rejected" {
			if e = store.ResetVersion(ctx, r.VersionID); e != nil {
				return e
			}
		}
		return store.StartValidation(ctx, id, r.VersionID, token, s.now().Add(60*time.Second))
	})
	if e != nil || terminal {
		return r.Upload, e
	}
	hash, size, validationErr := s.store.Snapshot(r.StagingKey, token)
	failure := "MEDIA_INVALID"
	var media Media
	if validationErr != nil {
		validationErr = ErrUnavailable
	} else if hash != r.ExpectedSHA || size != r.ExpectedSize {
		validationErr = ErrMediaInvalid
		failure = "DIGEST_MISMATCH"
	} else {
		path, pathErr := s.store.Path(token)
		if pathErr != nil {
			validationErr = ErrUnavailable
		} else {
			media, validationErr = s.validator.Validate(ctx, path, r.ContentType)
		}
	}
	location := storage.Location{Provider: s.store.Provider(), Key: token}
	if validationErr == nil {
		if publisher, ok := s.store.(finalPublisher); ok {
			// Check the current authorization and lease before starting an external
			// write, then release all locks. Publication checks them again below.
			var leaseUntil time.Time
			guard := func(checkCtx context.Context) error {
				return s.with(checkCtx, session, wid, func(store UploadStore) error {
					current, err := store.LockUpload(checkCtx, session.UserID, wid, id)
					if err != nil {
						return err
					}
					if current.State != "validating" || current.Token != token || current.LeaseUntil == nil || !(*current.LeaseUntil).After(s.now()) {
						return kernel.ErrConflict
					}
					leaseUntil = (*current.LeaseUntil)
					return nil
				})
			}
			if e = guard(ctx); e != nil {
				return Upload{}, e
			}
			publishCtx, cancel := context.WithTimeout(ctx, leaseUntil.Sub(s.now()))
			location, validationErr = publisher.Publish(publishCtx, token, hash, size, guard)
			cancel()
		} else if location.Provider != "local-development" {
			// A provider label without an actual transport cannot publish cloud bytes.
			validationErr = ErrUnavailable
		}
	}
	infra := validationErr != nil && !errors.Is(validationErr, ErrMediaInvalid)
	var out Upload
	e = s.with(ctx, session, wid, func(store UploadStore) error {
		current, e := store.LockUpload(ctx, session.UserID, wid, id)
		if e != nil {
			return e
		}
		if current.State != "validating" || current.Token != token || current.LeaseUntil == nil || !(*current.LeaseUntil).After(s.now()) {
			return kernel.ErrConflict
		}
		state, versionState, action := "ready", "ready", "asset_validated"
		var fail *string
		var metadata *Media
		if infra {
			state, versionState, action = "uploaded", "pending", "asset_validation_unavailable"
			reason := "VALIDATION_UNAVAILABLE"
			fail = &reason
		} else if validationErr != nil {
			state, versionState, action = "rejected", "rejected", "asset_rejected"
			fail = &failure
		} else {
			metadata = &media
		}
		result := VersionResult{State: versionState, Media: metadata}
		if hash != "" && size > 0 {
			result.SHA256 = &hash
			result.ByteSize = &size
		}
		if e = store.SaveVersion(ctx, r.VersionID, result); e != nil {
			return e
		}
		if state == "ready" {
			if e = store.SaveReplica(ctx, ReplicaRecord{ID: kernel.NewID(), WorkspaceID: wid, VersionID: r.VersionID, Location: location, SHA256: hash, ByteSize: size, CreatedAt: s.now()}); e != nil {
				return e
			}
		}
		if e = store.FinishValidation(ctx, id, state, fail); e != nil {
			return e
		}
		if e = s.audit(ctx, store, session, wid, id, action); e != nil {
			return e
		}
		current, e = store.LockUpload(ctx, session.UserID, wid, id)
		out = current.Upload
		return e
	})
	if e != nil {
		return out, e
	}
	if infra {
		return out, ErrUnavailable
	}
	return out, nil
}
