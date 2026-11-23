package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"time"
)

type ProjectFact struct {
	Name     string
	Revision int64
}
type ProjectReceipt struct{ Name, ID string }
type ProjectPosition struct {
	ID        string
	CreatedAt time.Time
}

// ProjectStore 不管理事务生命周期；所有方法使用调用方同一授权事务。
type ProjectStore interface {
	ReadProject(context.Context, string, string, bool) (ProjectFact, error)
	FindProjectReceipt(context.Context, string, string, string) (ProjectReceipt, bool, error)
	InsertProject(context.Context, string, string, string, string, string) error
	AdvanceProject(context.Context, string, string, int64) error
	HasStaleStoryboard(context.Context, string, string, int64) (bool, error)
	ListProjects(context.Context, string, string, *ProjectPosition, int) ([]ProjectPosition, error)
}
type StoredStoryboard struct {
	Storyboard
	ProjectRevision *int64
}
type StoryboardStore interface {
	ProjectStore
	ReadStoryboard(context.Context, string, string, string, bool, bool) (StoredStoryboard, error)
	InsertStoryboard(context.Context, string, string, StoredStoryboard) error
	UpdateStoryboard(context.Context, string, string, StoredStoryboard, int64) error
	ConfirmStoredStoryboard(context.Context, string, string, string) error
	AppendStoryboardRevision(context.Context, StoredStoryboard, bool) error
}
type Transactions func(context.Context, identity.Session, string, func(StoryboardStore) error) error
