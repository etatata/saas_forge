package usecase

import (
	"context"
	"strings"
)

type AuditRecord struct {
	ActorUserID  string
	WorkspaceID  string
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     map[string]any
}

type Auditor interface {
	AppendAudit(context.Context, AuditRecord) error
}

func Redact(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if len(value) <= 4 {
		return "****"
	}
	return value[:2] + "****" + value[len(value)-2:]
}
