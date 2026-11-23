package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dianying.local/backend/internal/filevault/storage"
	"dianying.local/backend/internal/identity"
)

type publicationWire struct {
	mu            sync.Mutex
	data          []byte
	objects       map[string][]byte
	puts          int
	mode          string
	beforePut     func() error
	beforeRequest func(*http.Request)
}

func (w *publicationWire) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	status, body := 200, ""
	if w.beforeRequest != nil {
		w.beforeRequest(r)
	}
	switch {
	case r.Method == "PUT":
		if w.beforePut != nil {
			if err := w.beforePut(); err != nil {
				return nil, err
			}
		}
		w.puts++
		if w.mode == "write-failure" {
			return nil, errors.New("synthetic transport failure")
		}
		if w.objects == nil {
			w.objects = make(map[string][]byte)
		}
		if _, exists := w.objects[r.URL.Path]; exists {
			status, body = 412, "<Error><Code>PreconditionFailed</Code></Error>"
		} else {
			w.data, _ = io.ReadAll(r.Body)
			w.objects[r.URL.Path] = append([]byte(nil), w.data...)
		}
	case r.URL.Query().Has("versioning"):
		body = "<VersioningConfiguration></VersioningConfiguration>"
	case r.URL.Query().Has("location"):
		body = "<LocationConstraint>oss-cn-beijing</LocationConstraint>"
	case r.URL.Query().Has("acl"):
		body = "<AccessControlPolicy><AccessControlList><Grant>private</Grant></AccessControlList></AccessControlPolicy>"
	case r.Method == "GET":
		if data, exists := w.objects[r.URL.Path]; exists {
			body = string(data)
		} else {
			status, body = 404, "<Error><Code>NoSuchKey</Code></Error>"
		}
		if w.mode == "corrupt-readback" {
			body = "corrupt bytes"
		}
		if w.mode == "read-failure" {
			return nil, errors.New("synthetic read failure")
		}
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func publicationRemote(t *testing.T, provider string, wire *publicationWire) storage.Remote {
	t.Helper()
	b := storage.Backend{ID: "verified-test-backend", Provider: "aliyun_oss", Bucket: "synthetic-private", Region: "cn-beijing", Endpoint: "https://oss-cn-beijing.aliyuncs.com", OSSWriteMode: "cloud_test"}
	if provider == "r2" {
		b.Provider, b.Region, b.Endpoint = "cloudflare_r2", "auto", "https://synthetic.r2.cloudflarestorage.com"
	}
	b.Credentials.IDEnv, b.Credentials.SecretEnv = "SYNTHETIC_ID", "SYNTHETIC_SECRET"
	r, err := storage.NewRemote(b, func(string) string { return "synthetic-test-value" }, "verification/publication/", &http.Client{Transport: wire})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Without cloud publication in Complete, local bytes could be recorded as a
// cloud replica even though the provider never received them.
func TestCloudUploadPublishesVerifiedBytesAndExactReplicaLocation(t *testing.T) {
	for _, provider := range []string{"oss", "r2"} {
		t.Run(provider, func(t *testing.T) {
			f := fixture(t)
			wire := &publicationWire{}
			cloud, err := NewCloudStore(provider, f.s.store, publicationRemote(t, provider, wire))
			if err != nil {
				t.Fatal("actual remote adapter unavailable", err)
			}
			f.s.store = cloud
			f.s.validator = DockerValidator{Image: mediaImage(t)}
			u, raw := f.create(t)
			if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			if wire.puts != 0 {
				t.Fatal("unvalidated staging was sent to cloud")
			}
			ready, err := f.s.Complete(context.Background(), f.session, f.wid, u.ID)
			if err != nil || ready.State != "ready" || !bytes.Equal(wire.data, raw) {
				t.Fatalf("verified bytes not published: state=%s err=%v", ready.State, err)
			}
			var gotProvider, backend, bucket, region, key string
			if err = f.db.QueryRow("SELECT provider,backend_id,storage_bucket,storage_region,storage_key FROM file_replicas WHERE version_id=$1", u.VersionID).Scan(&gotProvider, &backend, &bucket, &region, &key); err != nil {
				t.Fatal(err)
			}
			wantRegion := "cn-beijing"
			if provider == "r2" {
				wantRegion = "auto"
			}
			if gotProvider != provider || backend != "verified-test-backend" || bucket != "synthetic-private" || region != wantRegion || !strings.HasPrefix(key, "verification/publication/") || !objectKey.MatchString(strings.TrimPrefix(key, "verification/publication/")) {
				t.Fatal("replica location is incomplete or belongs to another backend")
			}
			if _, err = f.s.Complete(context.Background(), f.session, f.wid, u.ID); err != nil || wire.puts != 1 {
				t.Fatal("replay repeated cloud publication", err)
			}
		})
	}
}

func TestCloudPublicationFailuresNeverBecomeReady(t *testing.T) {
	for _, mode := range []string{"write-failure", "read-failure", "corrupt-readback"} {
		t.Run(mode, func(t *testing.T) {
			f := fixture(t)
			wire := &publicationWire{mode: mode}
			cloud, err := NewCloudStore("r2", f.s.store, publicationRemote(t, "r2", wire))
			if err != nil {
				t.Fatal(err)
			}
			f.s.store = cloud
			u, raw := f.create(t)
			if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			if _, err = f.s.Complete(context.Background(), f.session, f.wid, u.ID); !errors.Is(err, ErrUnavailable) {
				t.Fatal("cloud failure looked successful", err)
			}
			got, err := f.s.Get(context.Background(), f.session, f.wid, u.ID)
			if err != nil || got.State != "uploaded" {
				t.Fatal("cloud failure was not recoverable", got.State, err)
			}
			var count int
			if err = f.db.QueryRow("SELECT count(*) FROM file_replicas WHERE version_id=$1", u.VersionID).Scan(&count); err != nil || count != 0 {
				t.Fatal("unverified cloud replica was published", err)
			}
			wire.mode = ""
			ready, err := f.s.Complete(context.Background(), f.session, f.wid, u.ID)
			if err != nil || ready.State != "ready" || ready.VersionID != u.VersionID {
				t.Fatal("explicit retry failed or created another version", err)
			}
		})
	}
}

func TestExpiredValidatorCannotStartCloudPublication(t *testing.T) {
	f := fixture(t)
	wire := &publicationWire{}
	cloud, err := NewCloudStore("r2", f.s.store, publicationRemote(t, "r2", wire))
	if err != nil {
		t.Fatal(err)
	}
	f.s.store = cloud
	v := &blockingValidator{entered: make(chan struct{}), release: make(chan struct{})}
	f.s.validator = v
	u, raw := f.create(t)
	if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, e := f.s.Complete(context.Background(), f.session, f.wid, u.ID); done <- e }()
	<-v.entered
	f.clock.Add(61)
	close(v.release)
	if err = <-done; !errors.Is(err, identity.ErrConflict) {
		t.Fatal("expired completion was not fenced", err)
	}
	if wire.puts != 0 {
		t.Fatal("expired validator started a new cloud write")
	}
}

func TestCloudPublicationRechecksIdentityBeforeAndAfterExternalIO(t *testing.T) {
	for _, when := range []string{"before", "during"} {
		t.Run(when, func(t *testing.T) {
			f := fixture(t)
			wire := &publicationWire{}
			cloud, err := NewCloudStore("r2", f.s.store, publicationRemote(t, "r2", wire))
			if err != nil {
				t.Fatal(err)
			}
			f.s.store = cloud
			u, raw := f.create(t)
			if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			if when == "before" {
				v := &blockingValidator{entered: make(chan struct{}), release: make(chan struct{})}
				f.s.validator = v
				done := make(chan error, 1)
				go func() { _, e := f.s.Complete(context.Background(), f.session, f.wid, u.ID); done <- e }()
				<-v.entered
				if err = f.auth.Logout(context.Background(), identity.Merchant, f.raw); err != nil {
					t.Fatal(err)
				}
				close(v.release)
				err = <-done
				if wire.puts != 0 {
					t.Fatal("revoked actor started cloud publication")
				}
			} else {
				wire.beforePut = func() error {
					// A separate transaction can revoke the actor while transport runs.
					return f.auth.Logout(context.Background(), identity.Merchant, f.raw)
				}
				_, err = f.s.Complete(context.Background(), f.session, f.wid, u.ID)
				if wire.puts != 1 {
					t.Fatal("in-flight revocation was not exercised")
				}
			}
			if !errors.Is(err, identity.ErrUnauthenticated) {
				t.Fatal("revoked actor could publish", err)
			}
			var count int
			if err = f.db.QueryRow("SELECT count(*) FROM file_replicas WHERE version_id=$1", u.VersionID).Scan(&count); err != nil || count != 0 {
				t.Fatal("revocation left ready replica", err)
			}
		})
	}
}

func TestInvalidMediaNeverReachesCloudTransport(t *testing.T) {
	f := fixture(t)
	wire := &publicationWire{}
	cloud, err := NewCloudStore("r2", f.s.store, publicationRemote(t, "r2", wire))
	if err != nil {
		t.Fatal(err)
	}
	f.s.store = cloud
	f.s.validator = DockerValidator{Image: mediaImage(t)}
	raw := []byte("<svg onload='malicious()'/>")
	digest := sha256.Sum256(raw)
	input := Input{Name: "disguised.png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(digest[:]), RightsBasis: "synthetic"}
	u, err := f.s.Create(context.Background(), f.session, f.wid, input, "invalid-cloud-input")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	rejected, err := f.s.Complete(context.Background(), f.session, f.wid, u.ID)
	if err != nil || rejected.State != "rejected" || wire.puts != 0 {
		t.Fatal("invalid media reached cloud or ready", rejected.State, err)
	}
}

func TestLeaseExpiryDuringCloudPreflightPreventsPut(t *testing.T) {
	for _, provider := range []string{"oss", "r2"} {
		t.Run(provider, func(t *testing.T) {
			f := fixture(t)
			wire := &publicationWire{}
			versionChecks := 0
			wire.beforeRequest = func(r *http.Request) {
				if r.URL.Query().Has("versioning") {
					versionChecks++
				}
				if (provider == "r2" && r.Method == "HEAD") || (provider == "oss" && versionChecks == 2) {
					f.clock.Add(61)
				}
			}
			cloud, err := NewCloudStore(provider, f.s.store, publicationRemote(t, provider, wire))
			if err != nil {
				t.Fatal(err)
			}
			f.s.store = cloud
			u, raw := f.create(t)
			if _, err = f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			if _, err = f.s.Complete(context.Background(), f.session, f.wid, u.ID); !errors.Is(err, identity.ErrConflict) {
				t.Fatal("expired publisher was not fenced", err)
			}
			if wire.puts != 0 {
				t.Fatal("preflight crossed lease boundary and still started PUT")
			}
		})
	}
}

func TestExistingCloudObjectMustMatchValidatedBytes(t *testing.T) {
	local, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	wire := &publicationWire{}
	cloud, err := NewCloudStore("r2", local, publicationRemote(t, "r2", wire))
	if err != nil {
		t.Fatal(err)
	}
	key := "00000000-0000-0000-0000-000000000001"
	if _, _, err = local.Write(key, strings.NewReader("abc")); err != nil {
		t.Fatal(err)
	}
	guard := func(context.Context) error { return nil }
	hash := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	first, err := cloud.Publish(context.Background(), key, hash, 3, guard)
	if err != nil {
		t.Fatal(err)
	}
	again, err := cloud.Publish(context.Background(), key, hash, 3, guard)
	if err != nil || first != again {
		t.Fatal("same verified object could not be recovered", err)
	}
	path, err := local.Path(key)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("replacement"))
	if _, err = cloud.Publish(context.Background(), key, hex.EncodeToString(sum[:]), 11, guard); !errors.Is(err, storage.ErrIntegrity) {
		t.Fatal("different existing bytes were adopted", err)
	}
	if string(wire.data) != "abc" {
		t.Fatal("existing final object was overwritten")
	}
}
