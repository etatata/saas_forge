package workspace

import "context"

func NameAndRole(ctx context.Context, q Access, uid, wid string, lock bool) (string, string, error) {
	return q.NameAndRole(ctx, uid, wid, lock)
}

// LockExecutionMember checks current membership under the workspace lock. The
// caller must already hold the originating merchant account lock.
func LockExecutionMember(ctx context.Context, q Access, uid, wid string) (bool, error) {
	_, role, err := q.NameAndRole(ctx, uid, wid, true)
	if err != nil {
		return false, err
	}
	return ValidRole(role), nil
}
