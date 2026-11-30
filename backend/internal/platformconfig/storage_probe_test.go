package platformconfig

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
)

type probeTarget struct {
	port.ProjectStore
	objects                                             map[string][]byte
	collision, overwrite, public, corrupt, cleanupError bool
	deletes                                             int
}

func (p *probeTarget) Create(_ context.Context, key string, in io.ReadSeeker, _ int64, _ string) error {
	if p.collision {
		return port.ErrExists
	}
	if _, exists := p.objects[key]; exists && !p.overwrite {
		return port.ErrExists
	}
	b, err := io.ReadAll(in)
	p.objects[key] = b
	return err
}
func (p *probeTarget) Open(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := p.objects[key]
	if !ok {
		return nil, port.ErrMissing
	}
	if p.corrupt {
		b = []byte("unexpected")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}
func (p *probeTarget) AnonymousRead(context.Context, string) error {
	if p.public {
		return nil
	}
	return port.ErrDenied
}
func (p *probeTarget) Delete(_ context.Context, key string) error {
	p.deletes++
	if p.cleanupError {
		return errors.New("provider failure")
	}
	delete(p.objects, key)
	return nil
}
func TestStorageCandidateProbeInspectsOnlyItsOwnObject(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		target     probeTarget
		deletes    int
	}{
		{"private immutable", "passed", probeTarget{}, 1},
		{"random key collision", "failed", probeTarget{collision: true}, 0},
		{"overwritable", "failed", probeTarget{overwrite: true}, 1},
		{"anonymous read", "failed", probeTarget{public: true}, 1},
		{"corrupt read", "failed", probeTarget{corrupt: true}, 1},
		{"cleanup failure", "cleanup_failed", probeTarget{cleanupError: true}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.target.objects = map[string][]byte{"existing": []byte("keep")}
			status := probeStorageObject(context.Background(), &tc.target)
			require.Equal(t, tc.want, status)
			require.Equal(t, tc.deletes, tc.target.deletes)
			require.Equal(t, []byte("keep"), tc.target.objects["existing"])
		})
	}
}
