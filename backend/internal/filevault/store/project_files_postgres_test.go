package filevaultstore_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
	store "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/testutil"
)

type localObjects struct {
	port.ProjectStore
	values     map[string][]byte
	grants     []string
	failDelete bool
}

func (m *localObjects) Open(_ context.Context, k string) (io.ReadCloser, error) {
	b, ok := m.values[k]
	if !ok {
		return nil, port.ErrMissing
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}
func (m *localObjects) Create(_ context.Context, k string, r io.ReadSeeker, _ int64, _ string) error {
	if _, ok := m.values[k]; ok {
		return port.ErrExists
	}
	b, e := io.ReadAll(r)
	m.values[k] = b
	return e
}
func (m *localObjects) Delete(_ context.Context, k string) error {
	if m.failDelete {
		return port.ErrUnavailable
	}
	delete(m.values, k)
	return nil
}
func (m *localObjects) SignGet(_ context.Context, k string, ttl time.Duration) (port.SignedRequest, error) {
	m.grants = append(m.grants, k)
	return port.SignedRequest{URL: "https://files.example/" + k, ExpiresAt: time.Now().Add(ttl)}, nil
}
func (m *localObjects) SignPut(ctx context.Context, k, _ string, _ int64, ttl time.Duration) (port.SignedRequest, error) {
	return m.SignGet(ctx, k, ttl)
}

type localGate struct{ remote *localObjects }

func (g localGate) BeginProjectOperation(context.Context, int64, string) (port.ProjectOperation, error) {
	return port.ProjectOperation{ID: kernel.NewID(), Revision: 1, Store: g.remote}, nil
}
func (g localGate) RegisterProjectSignature(context.Context, string, time.Time) error { return nil }
func (g localGate) FinishProjectOperation(context.Context, string) error              { return nil }
func (g localGate) ResumeProjectUpload(ctx context.Context, id string) (port.ProjectOperation, error) {
	return port.ProjectOperation{ID: id, Store: g.remote, Revision: 1}, nil
}

func projectFixture(t *testing.T) (files.ProjectService, *localObjects, string, string, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	var schema, wid, uid string
	require.NoError(t, db.QueryRow("SELECT current_schema()").Scan(&schema))
	cfg, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, db.QueryRow("INSERT INTO workspaces(name,slug) VALUES ('Workspace','test-files') RETURNING id").Scan(&wid))
	require.NoError(t, db.QueryRow("INSERT INTO users(email) VALUES ('files@example.test') RETURNING id").Scan(&uid))
	_, err = db.Exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'owner')", wid, uid)
	require.NoError(t, err)
	cloud := &localObjects{values: map[string][]byte{}}
	locks, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	require.NoError(t, err)
	t.Cleanup(locks.Close)
	repo := &store.ProjectFiles{DB: pool, LockPool: locks, LockWriter: workspacestore.LockFileWriter}
	gate := localGate{cloud}
	svc := files.ProjectService{Repo: repo, Gate: gate, AdmitUpload: func(ctx context.Context, req files.Session) (files.Session, error) {
		op, err := gate.BeginProjectOperation(ctx, 0, "upload")
		if err != nil {
			return files.Session{}, err
		}
		req.Operation, req.Revision = op.ID, op.Revision
		return repo.Save(ctx, req)
	}}
	svc.AdmitDelete = func(ctx context.Context, wid, id string) error {
		op, err := gate.BeginProjectOperation(ctx, 0, "delete")
		if err != nil {
			return err
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return store.ClaimDelete(ctx, tx, wid, id, op) })
	}
	svc.ResumeDelete = gate.ResumeProjectUpload
	return svc, cloud, wid, uid, db
}

func TestProjectFilesPreserveIdentityAndRejectCorruptStaging(t *testing.T) {
	ctx := context.Background()
	s, cloud, wid, uid, db := projectFixture(t)
	content := []byte("user file")
	sum := sha256.Sum256(content)
	input := files.FileInput{Name: "attachment.txt", Size: int64(len(content)), ContentType: "text/plain", SHA256: hex.EncodeToString(sum[:])}
	upload, err := s.Create(ctx, wid, uid, "request", input)
	require.NoError(t, err)
	require.NotNil(t, upload.Grant)
	replay, err := s.Create(ctx, wid, uid, "request", input)
	require.NoError(t, err)
	require.Equal(t, upload.ID, replay.ID)
	stage := cloud.grants[0]
	cloud.values[stage] = content
	_, err = s.Complete(ctx, wid, uid, upload.ID, nil)
	require.NoError(t, err)
	require.NoError(t, s.RunPending(ctx))
	state, err := s.Status(ctx, wid, uid, upload.ID)
	require.NoError(t, err)
	require.Equal(t, "ready", state.Status)
	list, err := s.List(ctx, wid)
	require.NoError(t, err)
	require.Len(t, list, 1)
	final := list[0].Key
	cloud.values[stage] = []byte("replayed")
	_, err = s.Access(ctx, wid, upload.FileID, "download")
	require.NoError(t, err)
	delete(cloud.values, final)
	_, err = s.Access(ctx, wid, upload.FileID, "preview")
	require.ErrorIs(t, err, port.ErrMissing)
	cloud.values[final] = []byte("bad bytes")
	_, err = s.Access(ctx, wid, upload.FileID, "preview")
	require.ErrorIs(t, err, files.ErrIntegrity)
	cloud.values[final] = content
	_, err = s.Access(ctx, wid, upload.FileID, "preview")
	require.NoError(t, err)
	_, err = s.Access(ctx, kernel.NewID(), upload.FileID, "download")
	require.ErrorIs(t, err, files.ErrNotFound)
	require.NoError(t, s.Delete(ctx, wid, upload.FileID))
	for index, data := range [][]byte{[]byte("mismatch"), nil} {
		u, err := s.Create(ctx, wid, uid, fmt.Sprint(index), input)
		require.NoError(t, err)
		if data != nil {
			cloud.values[cloud.grants[len(cloud.grants)-1]] = data
		}
		_, err = s.Complete(ctx, wid, uid, u.ID, nil)
		require.NoError(t, err)
		require.NoError(t, s.RunPending(ctx))
		failed, err := s.Status(ctx, wid, uid, u.ID)
		require.NoError(t, err)
		require.Equal(t, "rejected", failed.Status)
	}
	var unknown string
	require.NoError(t, db.QueryRow("INSERT INTO storage_objects(workspace_id,purpose,object_key,version) VALUES ($1,'legacy','unknown-physical-key','v1') RETURNING id", wid).Scan(&unknown))
	require.ErrorIs(t, s.Delete(ctx, wid, unknown), files.ErrIntegrity)
}

func (m *localObjects) BeginMultipart(context.Context, string, string) (string, error) {
	return "local-upload", nil
}
func (m *localObjects) SignPart(ctx context.Context, key, _ string, n int32, _ int64, ttl time.Duration) (port.SignedRequest, error) {
	return m.SignGet(ctx, fmt.Sprintf("%s.part%d", key, n), ttl)
}
func (m *localObjects) CompleteMultipart(_ context.Context, key, _ string, parts []port.CompletedPart) error {
	var all bytes.Buffer
	for _, p := range parts {
		k := fmt.Sprintf("%s.part%d", key, p.Number)
		data, ok := m.values[k]
		if !ok {
			return port.ErrMissing
		}
		all.Write(data)
		delete(m.values, k)
	}
	m.values[key] = all.Bytes()
	return nil
}
func (m *localObjects) AbortMultipart(_ context.Context, key, _ string) error {
	for k := range m.values {
		if strings.HasPrefix(k, key+".part") {
			delete(m.values, k)
		}
	}
	return nil
}

func TestProjectVideoPartRetryAndCancellation(t *testing.T) {
	ctx := context.Background()
	svc, remote, wid, uid, _ := projectFixture(t)
	target := filepath.Join(t.TempDir(), "small.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:d=0.4", "-c:v", "mpeg4", target).Run())
	movie, err := os.ReadFile(target)
	require.NoError(t, err)
	free := make([]byte, files.SingleLimit+17)
	binary.BigEndian.PutUint32(free[:4], uint32(len(free)))
	copy(free[4:8], "free")
	movie = append(movie, free...)
	sum := sha256.Sum256(movie)
	input := files.FileInput{Name: "video.mp4", ContentType: "video/mp4", Size: int64(len(movie)), SHA256: hex.EncodeToString(sum[:])}
	upload, err := svc.Create(ctx, wid, uid, "multipart", input)
	require.NoError(t, err)
	require.Equal(t, "multipart", upload.Mode)
	var parts []port.CompletedPart
	for start := int64(0); start < int64(len(movie)); start += files.PartSize {
		n := int32(len(parts) + 1)
		_, err := svc.Part(ctx, wid, uid, upload.ID, n)
		require.NoError(t, err)
		key := remote.grants[len(remote.grants)-1]
		if n == 1 {
			remote.values[key] = []byte("partial")
			_, err = svc.Part(ctx, wid, uid, upload.ID, n)
			require.NoError(t, err)
			require.Equal(t, key, remote.grants[len(remote.grants)-1])
		}
		remote.values[key] = movie[start:min(start+files.PartSize, int64(len(movie)))]
		parts = append(parts, port.CompletedPart{Number: n, ETag: fmt.Sprint(n)})
	}
	_, err = svc.Complete(ctx, wid, uid, upload.ID, parts)
	require.NoError(t, err)
	require.NoError(t, svc.RunPending(ctx))
	out, err := svc.Complete(ctx, wid, uid, upload.ID, parts)
	require.NoError(t, err)
	require.Equal(t, "ready", out.Status)
	grant, err := svc.Access(ctx, wid, upload.FileID, "preview")
	require.NoError(t, err)
	require.NotEmpty(t, grant.URL)
	other, err := svc.Create(ctx, wid, uid, "cancel", input)
	require.NoError(t, err)
	_, err = svc.Part(ctx, wid, uid, other.ID, 1)
	require.NoError(t, err)
	orphan := remote.grants[len(remote.grants)-1]
	remote.values[orphan] = movie[:32]
	require.NoError(t, svc.Cancel(ctx, wid, uid, other.ID))
	require.NoError(t, svc.RunPending(ctx))
	require.NotContains(t, remote.values, orphan)
}

func TestSingleStagingCleanupWaitsForOutstandingPut(t *testing.T) {
	ctx := context.Background()
	svc, remote, wid, uid, db := projectFixture(t)
	body := []byte("staging")
	digest := sha256.Sum256(body)
	u, err := svc.Create(ctx, wid, uid, "late-put", files.FileInput{Name: "test.txt", ContentType: "text/plain", Size: int64(len(body)), SHA256: hex.EncodeToString(digest[:])})
	require.NoError(t, err)
	key := remote.grants[len(remote.grants)-1]
	remote.values[key] = body
	_, err = svc.Complete(ctx, wid, uid, u.ID, nil)
	require.NoError(t, err)
	require.NoError(t, svc.RunPending(ctx))
	require.Contains(t, remote.values, key, "keep the existing conditional-create target until all PUT grants expire")
	_, err = db.Exec("UPDATE project_file_uploads SET staging_signed_until=now()-interval '1 second' WHERE id=$1", u.ID)
	require.NoError(t, err)
	require.NoError(t, svc.RunPending(ctx))
	require.NotContains(t, remote.values, key)
}

func (m *localObjects) SignDownload(ctx context.Context, key, name string, ttl time.Duration) (port.SignedRequest, error) {
	return m.SignGet(ctx, key, ttl)
}

func TestWorkerCannotPublishAfterMembershipRemoval(t *testing.T) {
	ctx := context.Background()
	svc, cloud, wid, uid, db := projectFixture(t)
	body := []byte("private")
	sum := sha256.Sum256(body)
	u, err := svc.Create(ctx, wid, uid, "revoked", files.FileInput{Name: "private.txt", ContentType: "text/plain", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])})
	require.NoError(t, err)
	cloud.values[cloud.grants[0]] = body
	_, err = svc.Complete(ctx, wid, uid, u.ID, nil)
	require.NoError(t, err)
	_, err = db.Exec("DELETE FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", wid, uid)
	require.NoError(t, err)
	require.NoError(t, svc.RunPending(ctx))
	rows, err := svc.List(ctx, wid)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestPendingDeleteStaysHiddenAndResumesOnSource(t *testing.T) {
	ctx := context.Background()
	svc, remote, wid, _, db := projectFixture(t)
	data := []byte("private")
	sum := sha256.Sum256(data)
	key := "workspaces/" + wid + "/files/" + kernel.NewID() + "/v1"
	var id string
	require.NoError(t, db.QueryRow("INSERT INTO storage_objects(workspace_id,purpose,object_key,logical_key,version,content_sha256,content_bytes) VALUES ($1,'attachment',$2,$2,'v1',$3,$4) RETURNING id", wid, key, hex.EncodeToString(sum[:]), len(data)).Scan(&id))
	remote.values[key] = data
	remote.failDelete = true
	require.Error(t, svc.Delete(ctx, wid, id))
	list, err := svc.List(ctx, wid)
	require.NoError(t, err)
	require.Empty(t, list, "stop serving the accepted delete before retrying remote I/O")
	remote.failDelete = false
	require.NoError(t, svc.RunPending(ctx))
	require.NotContains(t, remote.values, key)
	require.NoError(t, svc.Delete(ctx, wid, id))
}
