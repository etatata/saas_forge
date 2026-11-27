package filevault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"saasforge.local/backend/internal/filevault/port"
)

// ReplicaRef is the immutable byte fact recorded for one physical copy.
// Location identifies the provider object and never contains credentials.
type ReplicaRef struct {
	Location       port.Location
	SHA256         string
	ByteSize       int64
	RoutingVersion int64
}

// ReplicaReader and ReplicaWriter adapt a provider-neutral object store to the
// copy and failover operations below. Callers keep authorization and database
// locks outside these functions.
type ReplicaReader func(context.Context, string) ([]byte, error)
type ReplicaWriter func(context.Context, string, []byte) (port.Receipt, error)
type ReplicaDeleter func(context.Context, string) error

type ReplicaReadResult struct {
	Reference ReplicaRef
	Bytes     []byte
	Degraded  bool
}

// VerifyReplicaBytes checks the recorded immutable fact before bytes enter a
// business operation. A corrupt or incomplete object is unavailable.
func VerifyReplicaBytes(raw []byte, ref ReplicaRef) error {
	if ref.SHA256 == "" || ref.ByteSize < 0 || int64(len(raw)) != ref.ByteSize {
		return ErrUnavailable
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != ref.SHA256 {
		return ErrUnavailable
	}
	return nil
}

// ReadReplicaSet returns the first verified copy. A later copy is marked
// degraded when an earlier recorded copy was unavailable or corrupt.
func ReadReplicaSet(ctx context.Context, refs []ReplicaRef, read ReplicaReader) (ReplicaReadResult, error) {
	if read == nil || len(refs) == 0 {
		return ReplicaReadResult{}, ErrUnavailable
	}
	degraded := false
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return ReplicaReadResult{}, err
		}
		raw, err := read(ctx, ref.Location.Key)
		if err != nil || VerifyReplicaBytes(raw, ref) != nil {
			degraded = true
			continue
		}
		return ReplicaReadResult{Reference: ref, Bytes: raw, Degraded: degraded}, nil
	}
	return ReplicaReadResult{}, ErrUnavailable
}

// CopyReplica reads and verifies a source copy before writing a new immutable
// destination object. The destination is accepted only when the provider
// receipt matches the same hash and size.
func CopyReplica(ctx context.Context, source ReplicaRef, read ReplicaReader, write ReplicaWriter, destination port.Location) (ReplicaRef, error) {
	if read == nil || write == nil || destination.Key == "" {
		return ReplicaRef{}, ErrUnavailable
	}
	raw, err := read(ctx, source.Location.Key)
	if err != nil {
		return ReplicaRef{}, err
	}
	if err = VerifyReplicaBytes(raw, source); err != nil {
		return ReplicaRef{}, err
	}
	receipt, err := write(ctx, destination.Key, raw)
	if err != nil {
		return ReplicaRef{}, err
	}
	if receipt.SHA256 != source.SHA256 || receipt.Size != source.ByteSize {
		return ReplicaRef{}, ErrUnavailable
	}
	destinationRef := ReplicaRef{Location: destination, SHA256: source.SHA256, ByteSize: source.ByteSize, RoutingVersion: source.RoutingVersion}
	return destinationRef, nil
}

// CleanupReplica removes only explicitly supplied orphan objects. Published
// file_replicas remain immutable and must be protected by the database guard.
func CleanupReplica(ctx context.Context, ref ReplicaRef, delete ReplicaDeleter, orphan bool) error {
	if delete == nil || !orphan || ref.Location.Key == "" {
		return errors.New("replica cleanup requires an orphan object")
	}
	return delete(ctx, ref.Location.Key)
}

// ReadRemoteReplica adapts a configured OSS/R2 remote while preserving its
// provider error boundary.
func ReadRemoteReplica(remote port.Remote) ReplicaReader {
	return func(ctx context.Context, key string) ([]byte, error) {
		if remote == nil {
			return nil, ErrUnavailable
		}
		raw, _, err := remote.Get(ctx, key)
		return raw, err
	}
}

func WriteRemoteReplica(remote port.Remote) ReplicaWriter {
	return func(ctx context.Context, key string, raw []byte) (port.Receipt, error) {
		if remote == nil {
			return port.Receipt{}, ErrUnavailable
		}
		return remote.PutNew(ctx, key, raw)
	}
}

func DeleteRemoteReplica(remote port.Remote) ReplicaDeleter {
	return func(ctx context.Context, key string) error {
		if remote == nil {
			return ErrUnavailable
		}
		return remote.Delete(ctx, key)
	}
}
