package platformconfig

import (
	"context"
	"dianying.local/backend/internal/identity"
	"time"
)

// ReadStore 在调用方事务内提供已发布事实与统一参数锁。
type ReadStore interface {
	AcquireParameterLock(context.Context) error
	ReadPublishedParameters(context.Context) ([]OperationParameter, error)
}
type Store interface {
	ReadStore
	ReadCurrent(context.Context, string) (OperationParameter, error)
	ReadVersion(context.Context, string, int, bool) (OperationParameter, error)
	ListVersions(context.Context, string) ([]OperationParameter, error)
	NextVersion(context.Context, string) (int, error)
	InsertDraft(context.Context, string, OperationParameter) error
	PublishVersion(context.Context, string, int, string, time.Time) (string, error)
	Audit(context.Context, string, string, string, map[string]any) error
}
type Transactions func(context.Context, identity.Session, string, func(Store, string) error) error
