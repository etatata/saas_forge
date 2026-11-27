package platformconfig

import "context"

// Manager is the application-facing port used by Admin API and workers.
type Manager interface {
	Current(context.Context, string) (Version, bool, error)
	History(context.Context, string) ([]Version, error)
	SaveDraft(context.Context, string, map[string]any, string, string, string) (Version, error)
	Publish(context.Context, string, int64, int64, string, string, string) (Version, error)
	Rollback(context.Context, string, int64, int64, string, string, string) (Version, error)
	Test(context.Context, string, map[string]any) error
}

type RepositoryManager struct{ Repository *Repository }

func (m RepositoryManager) Current(_ context.Context, namespace string) (Version, bool, error) {
	version, ok := m.Repository.Current(namespace)
	return version, ok, nil
}
func (m RepositoryManager) History(_ context.Context, namespace string) ([]Version, error) {
	return m.Repository.history(namespace), nil
}
func (m RepositoryManager) SaveDraft(_ context.Context, namespace string, payload map[string]any, actor, reason, key string) (Version, error) {
	return m.Repository.SaveDraft(namespace, payload, actor, reason, key)
}
func (m RepositoryManager) Publish(_ context.Context, namespace string, revision, expected int64, actor, reason, key string) (Version, error) {
	return m.Repository.Publish(namespace, revision, expected, actor, reason, key)
}
func (m RepositoryManager) Rollback(_ context.Context, namespace string, revision, expected int64, actor, reason, key string) (Version, error) {
	return m.Repository.Rollback(namespace, revision, expected, actor, reason, key)
}
func (m RepositoryManager) Test(_ context.Context, namespace string, payload map[string]any) error {
	return m.Repository.registry.Validate(namespace, payload)
}
