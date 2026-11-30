package usecase

import (
	"context"
	"errors"
	"io"
	"testing"

	"saasforge.local/backend/internal/filevault/port"
)

type rejectedParts struct {
	port.ProjectStore
	completeError error
}

func (r rejectedParts) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, port.ErrMissing
}
func (r rejectedParts) CompleteMultipart(context.Context, string, string, []port.CompletedPart) error {
	return r.completeError
}
func TestProjectWorkerRejectsInvalidPartReceipt(t *testing.T) {
	s := ProjectService{}
	u := Session{Upload: Upload{Mode: "multipart"}}
	for _, tc := range []struct{ cause, want error }{{port.ErrInvalidParts, ErrIntegrity}, {port.ErrUnavailable, port.ErrUnavailable}} {
		e := s.publish(context.Background(), u, rejectedParts{completeError: tc.cause})
		if !errors.Is(e, tc.want) {
			t.Fatalf("got %v want %v", e, tc.want)
		}
	}
}
