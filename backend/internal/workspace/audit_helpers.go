package workspace

import (
	"context"
)

type AuditEntry struct {
	ActorID, WorkspaceID, TargetID, Action string
	Details                                map[string]string
}

func (s *Service) audit(ctx context.Context, tx Session, entry AuditEntry) error {
	if tx == nil {
		return ErrInvalid
	}
	return tx.Audit(ctx, entry)
}
func (s *Service) workspaceAudit(ctx context.Context, tx Session, uid, wid, action string) error {
	return s.audit(ctx, tx, AuditEntry{ActorID: uid, WorkspaceID: wid, TargetID: wid, Action: action})
}
func (s *Service) renameAudit(ctx context.Context, tx Session, uid, wid string) error {
	return s.audit(ctx, tx, AuditEntry{ActorID: uid, TargetID: wid, Action: "workspace_renamed"})
}
func (s *Service) teamAudit(ctx context.Context, tx Session, uid, wid, target, action string, details map[string]string) error {
	if details == nil {
		details = map[string]string{}
	}
	return s.audit(ctx, tx, AuditEntry{ActorID: uid, WorkspaceID: wid, TargetID: target, Action: action, Details: details})
}
