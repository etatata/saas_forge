package apiserver

import (
	"context"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/httpapi/admin"
	"dianying.local/backend/internal/identity"
)

func adminTaskInputActions(s *application.TaskInputSupplements) admin.TaskInputActions {
	if s == nil {
		return admin.TaskInputActions{}
	}
	apply := func(action func(context.Context, identity.Session, application.TaskInputTarget, application.TaskInputCommand) (application.TaskInputAction, error)) func(context.Context, identity.Session, string, string, string, admin.TaskInputCommand) (any, error) {
		return func(ctx context.Context, session identity.Session, workspace, project, task string, in admin.TaskInputCommand) (any, error) {
			target := application.TaskInputTarget{WorkspaceID: workspace, ProjectID: project, TaskID: task}
			return action(ctx, session, target, application.TaskInputCommand(in))
		}
	}
	return admin.TaskInputActions{
		Read: func(ctx context.Context, session identity.Session, workspace, project, task string) (any, error) {
			return s.AdminView(ctx, session, application.TaskInputTarget{WorkspaceID: workspace, ProjectID: project, TaskID: task})
		},
		Request: apply(s.Request),
		Review:  apply(s.Review),
	}
}
