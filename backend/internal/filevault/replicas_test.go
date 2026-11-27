package filevault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"saasforge.local/backend/internal/filevault/storage"
)

type replicaMemory struct {
	objects map[string][]byte
	deletes []string
	corrupt map[string]bool
}

func (m *replicaMemory) read(_ context.Context, key string) ([]byte, error) {
	raw, ok := m.objects[key]
	if !ok {
		return nil, ErrUnavailable
	}
	if m.corrupt[key] {
		return []byte("corrupt"), nil
	}
	return append([]byte(nil), raw...), nil
}
func (m *replicaMemory) write(_ context.Context, key string, raw []byte) (storage.Receipt, error) {
	if _, ok := m.objects[key]; ok {
		return storage.Receipt{}, storage.ErrExists
	}
	m.objects[key] = append([]byte(nil), raw...)
	sum := sha256.Sum256(raw)
	return storage.Receipt{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))}, nil
}
func (m *replicaMemory) delete(_ context.Context, key string) error {
	delete(m.objects, key)
	m.deletes = append(m.deletes, key)
	return nil
}

func replicaRef(key string, raw []byte) ReplicaRef {
	sum := sha256.Sum256(raw)
	return ReplicaRef{Location: storage.Location{Provider: "r2", BackendID: "test", Bucket: "bucket", Region: "auto", Key: key}, SHA256: hex.EncodeToString(sum[:]), ByteSize: int64(len(raw))}
}

func TestReadReplicaSetFallsBackOnlyToVerifiedCopy(t *testing.T) {
	raw := []byte("verified bytes")
	first := replicaRef("first", raw)
	second := replicaRef("second", raw)
	m := &replicaMemory{objects: map[string][]byte{"first": []byte("wrong"), "second": raw}, corrupt: map[string]bool{}}
	got, err := ReadReplicaSet(context.Background(), []ReplicaRef{first, second}, m.read)
	if err != nil || got.Reference.Location.Key != "second" || !got.Degraded || string(got.Bytes) != string(raw) {
		t.Fatalf("fallback did not preserve verified bytes: %#v %v", got, err)
	}
}

func TestCopyReplicaVerifiesSourceAndDestinationReceipt(t *testing.T) {
	raw := []byte("copy me")
	source := replicaRef("source", raw)
	source.RoutingVersion = 7
	m := &replicaMemory{objects: map[string][]byte{"source": raw}, corrupt: map[string]bool{}}
	got, err := CopyReplica(context.Background(), source, m.read, m.write, storage.Location{Provider: "r2", BackendID: "test", Bucket: "bucket", Region: "auto", Key: "copy"})
	if err != nil || got.SHA256 != source.SHA256 || got.RoutingVersion != 7 || string(m.objects["copy"]) != string(raw) {
		t.Fatalf("copy changed immutable bytes: %#v %v", got, err)
	}
	m.corrupt["source"] = true
	if _, err = CopyReplica(context.Background(), source, m.read, m.write, storage.Location{Provider: "r2", BackendID: "test", Bucket: "bucket", Region: "auto", Key: "second-copy"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt source was copied: %v", err)
	}
}

func TestCleanupReplicaRequiresExplicitOrphanAndNeverDeletesPublishedByDefault(t *testing.T) {
	m := &replicaMemory{objects: map[string][]byte{"published": []byte("keep"), "orphan": []byte("remove")}, corrupt: map[string]bool{}}
	published := replicaRef("published", []byte("keep"))
	if err := CleanupReplica(context.Background(), published, m.delete, false); err == nil {
		t.Fatal("published replica cleanup was allowed")
	}
	if err := CleanupReplica(context.Background(), replicaRef("orphan", []byte("remove")), m.delete, true); err != nil || len(m.deletes) != 1 || m.deletes[0] != "orphan" {
		t.Fatal("explicit orphan cleanup failed", err, m.deletes)
	}
}
