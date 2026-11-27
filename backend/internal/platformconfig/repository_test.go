package platformconfig

import (
	"errors"
	"sync"
	"testing"
)

func TestRepositoryPublishesIdempotentlyWithExpectedRevision(t *testing.T) {
	repo := NewRepository(NewRegistry())
	draft, err := repo.SaveDraft("mail", map[string]any{"provider": "resend", "from": "noreply@example.test", "api_key": "secret"}, "admin-1", "initial", "draft-1")
	if err != nil {
		t.Fatal(err)
	}
	first, err := repo.Publish("mail", draft.Revision, 0, "admin-1", "publish", "publish-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.Publish("mail", draft.Revision, 0, "admin-1", "publish", "publish-1")
	if err != nil || second.Revision != first.Revision || len(repo.Audit("mail")) != 1 {
		t.Fatalf("publish was not idempotent: first=%#v second=%#v audits=%d err=%v", first, second, len(repo.Audit("mail")), err)
	}
	if _, err := repo.Publish("mail", draft.Revision, 99, "admin-1", "stale", "publish-2"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale publish error = %v", err)
	}
}

func TestRepositoryConcurrentPublishAllowsOneExpectedRevision(t *testing.T) {
	repo := NewRepository(NewRegistry())
	draft, err := repo.SaveDraft("oauth", map[string]any{"provider": "google", "client_id": "id", "issuer": "https://accounts.google.com"}, "admin-1", "initial", "draft-1")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repo.Publish("oauth", draft.Revision, 0, "admin-1", "publish", "publish-"+string(rune('a'+i)))
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	passed := 0
	for err := range results {
		if err == nil {
			passed++
			continue
		}
		if !errors.Is(err, ErrRevisionConflict) {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if passed != 1 {
		t.Fatalf("successful publishes = %d", passed)
	}
}

func TestRepositoryImportsEnvironmentOnlyWhenNamespaceHasNoPublishedVersion(t *testing.T) {
	repo := NewRepository(NewRegistry())
	first, imported, err := repo.ImportIfAbsent("mail", map[string]any{"provider": "resend", "from": "noreply@example.test", "api_key": "secret"})
	if err != nil || !imported || first.Source != "environment-import" {
		t.Fatalf("environment import = %#v imported=%v err=%v", first, imported, err)
	}
	second, imported, err := repo.ImportIfAbsent("mail", map[string]any{"provider": "resend", "from": "other@example.test", "api_key": "new-secret"})
	if err != nil || imported || second.Payload["from"] != "noreply@example.test" {
		t.Fatalf("existing published version was overwritten: %#v imported=%v err=%v", second, imported, err)
	}
}
