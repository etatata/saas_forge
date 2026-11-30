package projectfiles_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
	filestore "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
	platformstore "saasforge.local/backend/internal/platformconfig/store"
)

// Each bucket has a distinct physical prefix. Count attempts before checking
// availability so a fallback to a disconnected source is observable.
type cutoverBucket struct {
	*localObjects
	config       port.ProjectConfig
	disconnected bool
	requests     int
}

func newCutoverBucket(provider string) *cutoverBucket {
	cfg := port.ProjectConfig{Provider: provider, Bucket: "private-" + provider, Prefix: "root-" + provider,
		AccessKeyID: "matrix-" + provider, SecretAccessKey: "synthetic-" + provider}
	switch provider {
	case "s3":
		cfg.Region, cfg.Endpoint = "us-east-1", "https://s3.us-east-1.amazonaws.com"
	case "r2":
		cfg.Region, cfg.Endpoint = "auto", "https://matrix.r2.cloudflarestorage.com"
	case "oss":
		cfg.Region, cfg.Endpoint = "cn-beijing", "https://oss-cn-beijing.aliyuncs.com"
	}
	return &cutoverBucket{localObjects: &localObjects{values: map[string][]byte{}}, config: cfg}
}
func (b *cutoverBucket) physical(key string) string { return b.config.Prefix + "/" + key }
func (b *cutoverBucket) origin() string             { return "https://" + b.config.Bucket + ".example.test/" }
func (b *cutoverBucket) Provider() string           { return b.config.Provider }
func (b *cutoverBucket) request() error {
	b.requests++
	if b.disconnected {
		return port.ErrUnavailable
	}
	return nil
}
func (b *cutoverBucket) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := b.request(); err != nil {
		return nil, err
	}
	return b.localObjects.Open(ctx, b.physical(key))
}
func (b *cutoverBucket) Delete(ctx context.Context, key string) error {
	if err := b.request(); err != nil {
		return err
	}
	return b.localObjects.Delete(ctx, b.physical(key))
}
func (b *cutoverBucket) Create(ctx context.Context, key string, r io.ReadSeeker, size int64, ct string) error {
	if err := b.request(); err != nil {
		return err
	}
	return b.localObjects.Create(ctx, b.physical(key), r, size, ct)
}
func (b *cutoverBucket) AnonymousRead(context.Context, string) error {
	if err := b.request(); err != nil {
		return err
	}
	return port.ErrDenied
}
func (b *cutoverBucket) SignGet(_ context.Context, key string, ttl time.Duration) (port.SignedRequest, error) {
	if err := b.request(); err != nil {
		return port.SignedRequest{}, err
	}
	return port.SignedRequest{URL: b.origin() + b.physical(key), ExpiresAt: time.Now().Add(min(ttl, time.Second))}, nil
}
func (b *cutoverBucket) SignDownload(ctx context.Context, key, _ string, ttl time.Duration) (port.SignedRequest, error) {
	return b.SignGet(ctx, key, ttl)
}
func (b *cutoverBucket) SignPut(ctx context.Context, key, _ string, _ int64, ttl time.Duration) (port.SignedRequest, error) {
	return b.SignGet(ctx, key, ttl)
}

// Model an operator reconciling the published project-file prefixes with
// independent access, including deletions since the last copy.
func manualMirror(source, target *cutoverBucket) {
	srcPrefix, dstPrefix := source.physical("workspaces/"), target.physical("workspaces/")
	for physical := range target.values {
		if relative, ok := strings.CutPrefix(physical, dstPrefix); ok {
			if _, keep := source.values[srcPrefix+relative]; !keep {
				delete(target.values, physical)
			}
		}
	}
	for physical, body := range source.values {
		if relative, ok := strings.CutPrefix(physical, srcPrefix); ok {
			target.values[dstPrefix+relative] = bytes.Clone(body)
		}
	}
}

type matrixFile struct {
	workspace, name, mime, intent, id, key string
	body                                   []byte
}

func (f *matrixFile) upload(t *testing.T, svc *files.ProjectService, b *cutoverBucket, uid string) {
	t.Helper()
	ctx := context.Background()
	hash := sha256.Sum256(f.body)
	u, err := svc.Create(ctx, f.workspace, uid, f.name, files.FileInput{Name: f.name, ContentType: f.mime, Size: int64(len(f.body)), SHA256: hex.EncodeToString(hash[:])})
	require.NoError(t, err)
	require.NotNil(t, u.Grant)
	physical, ok := strings.CutPrefix(u.Grant.URL, b.origin())
	require.True(t, ok)
	logical, ok := strings.CutPrefix(physical, b.config.Prefix+"/")
	require.True(t, ok)
	require.NoError(t, b.Create(ctx, logical, bytes.NewReader(f.body), int64(len(f.body)), f.mime))
	_, err = svc.Complete(ctx, f.workspace, uid, u.ID, nil)
	require.NoError(t, err)
	require.NoError(t, svc.RunPending(ctx))
	file, err := svc.Repo.File(ctx, f.workspace, u.FileID)
	require.NoError(t, err)
	require.Equal(t, "ready", file.Status)
	f.id, f.key = u.FileID, file.Key
}

func (f matrixFile) verify(t *testing.T, svc *files.ProjectService, b *cutoverBucket) {
	t.Helper()
	grant, err := svc.Access(context.Background(), f.workspace, f.id, f.intent)
	require.NoError(t, err)
	require.Equal(t, b.origin()+b.physical(f.key), grant.URL)
	require.True(t, bytes.Equal(f.body, b.values[b.physical(f.key)]), "signed object must contain original bytes")
}

func TestDirectedProjectStorageCutovers(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	var pngFile bytes.Buffer
	require.NoError(t, png.Encode(&pngFile, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	target := filepath.Join(t.TempDir(), "sample.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:d=0.4", "-c:v", "mpeg4", target).Run())
	video, err := os.ReadFile(target)
	require.NoError(t, err)
	for _, src := range []string{"s3", "r2", "oss"} {
		for _, dst := range []string{"s3", "r2", "oss"} {
			if src != dst {
				t.Run(src+"_to_"+dst, func(t *testing.T) {
					runProjectCutover(t, newCutoverBucket(src), newCutoverBucket(dst), pngFile.Bytes(), video)
				})
			}
		}
	}
}

func runProjectCutover(t *testing.T, source, target *cutoverBucket, picture, video []byte) {
	t.Helper()
	ctx := context.Background()
	svc, _, wid, uid, db := projectFixture(t)
	var other string
	require.NoError(t, db.QueryRow("INSERT INTO workspaces(name,slug) VALUES ('Images','images') RETURNING id").Scan(&other))
	_, err := db.Exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'owner')", other, uid)
	require.NoError(t, err)
	m := platformstore.NewPostgresManager(svc.Repo.(*filestore.ProjectFiles).DB, nil)
	m.SetStorageInventory(filestore.ProjectFilesExist)
	require.NoError(t, m.ConfigureStorage(func(c port.ProjectConfig) (port.ProjectStore, error) {
		for _, b := range []*cutoverBucket{source, target} {
			if c == b.config {
				return b, nil
			}
		}
		return nil, port.ErrInvalidTarget
	}, bytes.Repeat([]byte{24}, 32)))
	svc.Gate = m
	svc.AdmitUpload = func(ctx context.Context, s files.Session) (saved files.Session, err error) {
		err = m.WithProjectUpload(ctx, func(tx pgx.Tx, op port.ProjectOperation) error {
			s.Operation, s.Revision = op.ID, op.Revision
			var writeErr error
			saved, writeErr = filestore.SaveUpload(ctx, tx, s)
			return writeErr
		})
		return
	}
	svc.AdmitDelete = func(ctx context.Context, wid, id string) error {
		return m.WithProjectDelete(ctx, func(tx pgx.Tx, op port.ProjectOperation) error { return filestore.ClaimDelete(ctx, tx, wid, id, op) })
	}
	svc.ResumeDelete = m.ResumeProjectDelete
	probe := func(revision, expected int64, key string) {
		t.Helper()
		p, err := m.ProbeStorage(ctx, revision, expected, "", "check candidate", key)
		require.NoError(t, err)
		require.Equal(t, "passed", p.Status)
	}
	draft := func(b *cutoverBucket, expected int64) int64 {
		t.Helper()
		c := b.config
		payload := map[string]any{"provider": c.Provider, "bucket": c.Bucket, "region": c.Region, "endpoint": c.Endpoint, "prefix": c.Prefix, "path_style": c.PathStyle, "access_key": c.AccessKeyID, "secret_key": c.SecretAccessKey}
		v, err := m.SaveDraft(ctx, "storage", payload, "", "prepare", c.Bucket)
		require.NoError(t, err)
		probe(v.Revision, expected, "probe-"+c.Bucket)
		return v.Revision
	}
	copyAndConfirm := func(from, to *cutoverBucket, expected, revision int64) {
		t.Helper()
		require.NoError(t, m.ChangeStorageMaintenance(ctx, "open", revision, expected, "", "drain", "open-"+to.Provider()))
		require.Eventually(t, func() bool {
			err := svc.RunPending(ctx)
			status, statusErr := m.StorageStatus(ctx, 0)
			return err == nil && statusErr == nil && status.PendingOperations == 0 && status.PendingUploads == 0 && status.LastSignedExpiry == nil
		}, 8*time.Second, 50*time.Millisecond)
		manualMirror(from, to)
		require.NoError(t, m.ChangeStorageMaintenance(ctx, "confirm", revision, expected, "", "copy reconciled", "confirm-"+to.Provider()))
	}

	first := draft(source, 0)
	_, err = m.Publish(ctx, "storage", first, 0, "", "first activation", "first")
	require.NoError(t, err)
	originals := []matrixFile{
		{workspace: wid, name: "attachment.txt", mime: "text/plain", intent: "download", body: []byte("original attachment")},
		{workspace: other, name: "image.png", mime: "image/png", intent: "preview", body: picture},
		{workspace: other, name: "video.mp4", mime: "video/mp4", intent: "preview", body: video},
	}
	for i := range originals {
		originals[i].upload(t, &svc, source, uid)
		originals[i].verify(t, &svc, source)
	}
	second := draft(target, first)
	copyAndConfirm(source, target, first, second)
	_, err = m.Publish(ctx, "storage", second, first, "", "switch", "forward")
	require.NoError(t, err)
	source.disconnected = true
	sourceBaseline := source.requests
	for _, f := range originals {
		f.verify(t, &svc, target)
	}

	file := originals[0]
	target.disconnected = true
	_, err = svc.Access(ctx, file.workspace, file.id, file.intent)
	require.ErrorIs(t, err, port.ErrUnavailable)
	target.disconnected = false
	key := target.physical(file.key)
	delete(target.values, key)
	require.Contains(t, source.values, source.physical(file.key))
	_, err = svc.Access(ctx, file.workspace, file.id, file.intent)
	require.ErrorIs(t, err, port.ErrMissing)
	target.values[key] = []byte("incorrect bytes")
	_, err = svc.Access(ctx, file.workspace, file.id, file.intent)
	require.ErrorIs(t, err, files.ErrIntegrity)
	target.values[key] = bytes.Clone(file.body)
	file.verify(t, &svc, target)
	newFile := matrixFile{workspace: wid, name: "new.txt", mime: "text/plain", intent: "download", body: []byte("created on target")}
	newFile.upload(t, &svc, target, uid)
	require.NoError(t, svc.Delete(ctx, wid, file.id))
	require.NotContains(t, target.values, key)
	require.Equal(t, sourceBaseline, source.requests, "all forward business requests must leave the disconnected source untouched")

	source.disconnected = false
	probe(first, second, "reverse-probe")
	copyAndConfirm(target, source, second, first)
	rolled, err := m.Rollback(ctx, "storage", first, second, "", "reverse after reconciliation", "reverse")
	require.NoError(t, err)
	require.Greater(t, rolled.Revision, second)
	target.disconnected = true
	targetBaseline := target.requests
	for _, f := range []matrixFile{originals[1], originals[2], newFile} {
		f.verify(t, &svc, source)
	}
	_, err = svc.Access(ctx, wid, file.id, file.intent)
	require.ErrorIs(t, err, files.ErrNotFound)
	require.NotContains(t, source.values, source.physical(file.key))
	afterRollback := matrixFile{workspace: other, name: "after-rollback.txt", mime: "text/plain", intent: "download", body: []byte("created after rollback")}
	afterRollback.upload(t, &svc, source, uid)
	afterRollback.verify(t, &svc, source)
	require.NoError(t, svc.Delete(ctx, other, afterRollback.id))
	require.NotContains(t, source.values, source.physical(afterRollback.key))
	require.Equal(t, targetBaseline, target.requests, "all reverse business requests must leave the disconnected target untouched")
}
