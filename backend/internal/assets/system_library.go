package assets

import (
	"context"
	"dianying.local/backend/internal/assets/facts"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
)

// SystemAssetScope holds the independent merchant-facing permissions of one system asset.
type SystemAssetScope = facts.SystemAssetScope

type SystemAssetImport = facts.SystemAssetImport

// PlatformSystemAsset is the operator view, including rights evidence and archive records.
type PlatformSystemAsset = facts.PlatformSystemAsset

type SystemAssetVersionDraft = facts.SystemAssetVersionDraft

// SystemLibrary maintains platform system assets. Before the content operations
// console (task 5.7) it is only reachable from the controlled cmd/system-asset command.
type SystemLibraryStore = facts.SystemLibraryStore
type SystemLibraryTransactions func(context.Context, func(SystemLibraryStore) error) error
type SystemLibraryAdminTransactions func(context.Context, identity.Session, string, func(SystemLibraryStore) error) error
type SystemLibraryConfig struct {
	Transactions      SystemLibraryTransactions
	AdminTransactions SystemLibraryAdminTransactions
	Store             ObjectStore
	Validator         Validator
	Operator          string
	Now               func() time.Time
}
type SystemLibrary struct {
	tx        SystemLibraryTransactions
	admin     SystemLibraryAdminTransactions
	store     ObjectStore
	validator Validator
	operator  string
	now       func() time.Time
}

func NewSystemLibrary(cfg SystemLibraryConfig) *SystemLibrary {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &SystemLibrary{tx: cfg.Transactions, admin: cfg.AdminTransactions, store: cfg.Store, validator: cfg.Validator, operator: strings.TrimSpace(cfg.Operator), now: cfg.Now}
}

// ForOperator keeps the library immutable while binding audit records to the
// authenticated admin handling one request.
func (l *SystemLibrary) ForOperator(operator string) *SystemLibrary {
	if l == nil {
		return nil
	}
	copy := *l
	copy.operator = strings.TrimSpace(operator)
	return &copy
}

// ForAdmin binds every subsequent operation to a fresh authorized admin
// transaction. The permission and session are rechecked while the transaction
// is open, so a revocation that races the handler cannot leave a write behind.
func (l *SystemLibrary) ForAdmin(session identity.Session, permission string) *SystemLibrary {
	if l == nil {
		return nil
	}
	copy := *l
	copy.operator = session.UserID
	copy.tx = nil
	if l.admin != nil {
		copy.tx = func(ctx context.Context, fn func(SystemLibraryStore) error) error {
			return l.admin(ctx, session, permission, fn)
		}
	}
	return &copy
}

// OpenSystemLibraryFromEnv uses the same explicit private directory and fixed decoder image as merchant uploads.
func OpenSystemLibraryFromEnv(tx SystemLibraryTransactions, admin SystemLibraryAdminTransactions, operator string) (*SystemLibrary, error) {
	mode, dir, image := os.Getenv("ASSET_DEV_MODE"), os.Getenv("DEV_ASSET_DIR"), os.Getenv("DEV_MEDIA_IMAGE")
	if mode != "true" || dir == "" || !imageID.MatchString(image) || tx == nil {
		return nil, errors.New("system asset import requires explicit local asset mode, private directory and fixed media image")
	}
	store, err := NewLocalStore(dir)
	if err != nil {
		return nil, err
	}
	return NewSystemLibrary(SystemLibraryConfig{Transactions: tx, AdminTransactions: admin, Store: store, Validator: DockerValidator{Image: image}, Operator: operator}), nil
}

func plainText(v string, limit int) bool {
	v = strings.TrimSpace(v)
	return utf8.ValidString(v) && v != "" && utf8.RuneCountInString(v) <= limit && !strings.ContainsFunc(v, unicode.IsControl)
}

func validSystemKind(kind string) bool {
	return kind == "music" || kind == "sound_effect" || kind == "image" || kind == "voice" || kind == "character"
}

func systemMediaKind(kind string) string {
	if kind == "image" || kind == "character" {
		return "image"
	}
	return "audio"
}

func validSystemImport(in SystemAssetImport) bool {
	audio := in.ContentType == "audio/wav"
	image := in.ContentType == "image/png" || in.ContentType == "image/jpeg"
	_, scope := in.Scope.Normalized()
	return plainText(in.Name, 100) && validSystemKind(in.Kind) && (((in.Kind == "image" || in.Kind == "character") && image) || ((in.Kind == "music" || in.Kind == "sound_effect" || in.Kind == "voice") && audio)) &&
		(in.RightsBasis == "self_owned" || in.RightsBasis == "synthetic") && plainText(in.EvidenceRef, 255) && scope
}

func (l *SystemLibrary) audit(ctx context.Context, store SystemLibraryStore, target any, action string, details map[string]any) error {
	return store.Audit(ctx, l.operator, target, action, details)
}

// Import validates a local self-owned or synthetic file exactly like a merchant
// upload and records it as one immutable platform file version.
func (l *SystemLibrary) Import(ctx context.Context, in SystemAssetImport, content io.Reader) (PlatformSystemAsset, error) {
	in.Name, in.EvidenceRef = strings.TrimSpace(in.Name), strings.TrimSpace(in.EvidenceRef)
	scope, _ := in.Scope.Normalized()
	if !plainText(l.operator, 200) || !validSystemImport(in) {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	if l.tx == nil || l.store == nil || l.validator == nil || l.store.Provider() != "local-development" {
		return PlatformSystemAsset{}, ErrUnavailable
	}
	validated, err := filevault.ValidatePlatform(ctx, l.store, l.validator, content, in.ContentType, systemMediaKind(in.Kind))
	digest := validated.SHA256()
	if errors.Is(err, identity.ErrInvalid) && digest == "" {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	if errors.Is(err, ErrMediaInvalid) {
		auditErr := l.tx(ctx, func(store SystemLibraryStore) error {
			return l.audit(ctx, store, nil, "system_asset.import_rejected", map[string]any{"name": in.Name, "kind": in.Kind, "contentType": in.ContentType, "sha256": digest, "failureCode": "MEDIA_INVALID"})
		})
		if auditErr != nil {
			return PlatformSystemAsset{}, auditErr
		}
		return PlatformSystemAsset{}, ErrMediaInvalid
	}
	if err != nil {
		return PlatformSystemAsset{}, ErrUnavailable
	}
	var out PlatformSystemAsset
	err = l.tx(ctx, func(store SystemLibraryStore) error {
		now := l.now().UTC().Truncate(time.Microsecond)
		id := identity.NewID()
		file, err := store.RegisterPlatformFile(ctx, validated, now)
		if err != nil {
			return err
		}
		if err := store.InsertAsset(ctx, id, file, in, scope, l.operator, now); err != nil {
			return err
		}
		if err := l.audit(ctx, store, id, "system_asset.import", map[string]any{"name": in.Name, "kind": in.Kind, "fileId": file, "sha256": validated.SHA256(), "byteSize": validated.ByteSize(), "rightsBasis": in.RightsBasis, "evidenceRef": in.EvidenceRef, "scope": scope}); err != nil {
			return err
		}
		out, err = store.ReadAsset(ctx, id, false)
		return err
	})
	return out, err
}

func (l *SystemLibrary) change(ctx context.Context, id string, fn func(SystemLibraryStore, PlatformSystemAsset, time.Time) error) (PlatformSystemAsset, error) {
	if !plainText(l.operator, 200) || !objectKey.MatchString(id) {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	if l.tx == nil {
		return PlatformSystemAsset{}, ErrUnavailable
	}
	var out PlatformSystemAsset
	err := l.tx(ctx, func(store SystemLibraryStore) error {
		current, err := store.ReadAsset(ctx, id, true)
		if err != nil {
			return err
		}
		if current.Status != "active" {
			return identity.ErrConflict
		}
		if err := fn(store, current, l.now().UTC().Truncate(time.Microsecond)); err != nil {
			return err
		}
		out, err = store.ReadAsset(ctx, id, false)
		return err
	})
	return out, err
}

// UpdateScope replaces the browse, preview and generation scopes of an active asset.
func (l *SystemLibrary) UpdateScope(ctx context.Context, id string, scope SystemAssetScope) (PlatformSystemAsset, error) {
	next, ok := scope.Normalized()
	if !ok {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	return l.change(ctx, id, func(store SystemLibraryStore, current PlatformSystemAsset, now time.Time) error {
		before, _ := current.Scope.Normalized()
		if before.Browsable == next.Browsable && before.Previewable == next.Previewable && len(before.GenerationPurposes) == len(next.GenerationPurposes) {
			return nil
		}
		if err := store.UpdateScope(ctx, id, next, now); err != nil {
			return err
		}
		return l.audit(ctx, store, id, "system_asset.scope_update", map[string]any{"before": before, "after": next})
	})
}

// SetListing controls ordinary discoverability. It does not archive the
// identity, so adopted project references remain valid.
func (l *SystemLibrary) SetListing(ctx context.Context, id string, listed bool, order int, reason string) (PlatformSystemAsset, error) {
	reason = strings.TrimSpace(reason)
	if !plainText(reason, 500) || order < -1000000 || order > 1000000 {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	return l.change(ctx, id, func(store SystemLibraryStore, current PlatformSystemAsset, now time.Time) error {
		if err := store.SetListing(ctx, id, listed, order, now); err != nil {
			return err
		}
		return l.audit(ctx, store, id, "system_asset.listing", map[string]any{"before": map[string]any{"listed": current.Listed, "sortOrder": current.SortOrder}, "after": map[string]any{"listed": listed, "sortOrder": order}, "reason": reason})
	})
}

// CreateVersion appends a draft snapshot for an existing immutable platform asset.
func (l *SystemLibrary) CreateVersion(ctx context.Context, id string, in SystemAssetVersionDraft) (string, error) {
	if !objectKey.MatchString(id) || !plainText(in.Name, 100) || !validSystemKind(in.Kind) || !objectKey.MatchString(in.FileID) {
		return "", identity.ErrInvalid
	}
	scope, ok := in.Scope.Normalized()
	if !ok || len(in.License) == 0 {
		return "", identity.ErrInvalid
	}
	if l.tx == nil || !plainText(l.operator, 200) {
		return "", ErrUnavailable
	}
	var out string
	err := l.tx(ctx, func(store SystemLibraryStore) error {
		version, err := store.ReadActiveHead(ctx, id)
		if err != nil {
			return err
		}
		version++
		license, err := json.Marshal(in.License)
		if err != nil {
			return err
		}
		scopeJSON, err := json.Marshal(scope)
		if err != nil {
			return err
		}
		out = identity.NewID()
		if err = store.InsertVersion(ctx, out, id, version, in, scopeJSON, license, l.operator, l.now().UTC()); err != nil {
			return err
		}
		return l.audit(ctx, store, id, "system_asset.version_draft", map[string]any{"version": version, "versionId": out})
	})
	return out, err
}

func (l *SystemLibrary) PublishVersion(ctx context.Context, id, versionID, reason string) (PlatformSystemAsset, error) {
	if !objectKey.MatchString(id) || !objectKey.MatchString(versionID) || !plainText(reason, 500) || l.tx == nil {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	var out PlatformSystemAsset
	err := l.tx(ctx, func(store SystemLibraryStore) error {
		fact, err := store.ReadVersion(ctx, id, versionID)
		if err != nil {
			return err
		}
		version, state := fact.Version, fact.State
		if state != "draft" {
			return identity.ErrConflict
		}
		now := l.now().UTC()
		if err := store.PublishVersion(ctx, versionID, l.operator, now); err != nil {
			return err
		}
		if err := store.AdvancePublishedHead(ctx, id, versionID, version, now); err != nil {
			return err
		}
		out, err = store.ReadAsset(ctx, id, false)
		if err != nil {
			return err
		}
		return l.audit(ctx, store, id, "system_asset.version_publish", map[string]any{"version": version, "versionId": versionID, "reason": reason})
	})
	return out, err
}

// Archive withdraws an asset from new browsing, preview and selection. Existing
// project references stay in place and are reported as affected.
func (l *SystemLibrary) Archive(ctx context.Context, id, reason string) (PlatformSystemAsset, error) {
	reason = strings.TrimSpace(reason)
	if !plainText(reason, 500) {
		return PlatformSystemAsset{}, identity.ErrInvalid
	}
	return l.change(ctx, id, func(store SystemLibraryStore, _ PlatformSystemAsset, now time.Time) error {
		if err := store.Archive(ctx, id, reason, l.operator, now); err != nil {
			return err
		}
		return l.audit(ctx, store, id, "system_asset.archive", map[string]any{"reason": reason})
	})
}

// List returns every platform asset, newest first, for operators.
func (l *SystemLibrary) List(ctx context.Context) ([]PlatformSystemAsset, error) {
	if l.tx == nil {
		return nil, ErrUnavailable
	}
	out := []PlatformSystemAsset{}
	err := l.tx(ctx, func(store SystemLibraryStore) error {
		var err error
		out, err = store.ListAssets(ctx)
		return err
	})
	return out, err
}
