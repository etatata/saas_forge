package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The external CLI is the boundary: a successful `run --rm` has finished its
// cleanup, while an unnecessary second command can outlive the caller's budget.
func TestCompositionSuccessfulAutoRemovedRunDoesNotSpendBudgetOnForcedCleanup(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in\nrun) printf sealed-output;;\nrm) exec sleep 3;;\n*) exit 2;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r := &CompositionRenderer{config: CompositionRenderConfig{Timeout: time.Second, TemporaryBytes: 1 << 20}}
	raw, err := r.run(ctx, dir, "/composition-file", "true", 128)
	if err != nil || string(raw) != "sealed-output" || ctx.Err() != nil {
		t.Fatal("successful auto-removed execution consumed the remaining caller budget", err, ctx.Err())
	}
}

func TestCompositionTimedOutRunRetainsSafeDeadlineCause(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in\nrun) sleep 5;;\nrm) exit 0;;\n*) exit 2;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	r := &CompositionRenderer{config: CompositionRenderConfig{Timeout: time.Second, TemporaryBytes: 1 << 20}}
	if _, err := r.run(ctx, dir, "/composition-file", "true", 128); !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("render deadline was indistinguishable from media or Docker failure", err)
	}
}
