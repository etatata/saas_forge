package platformruntime

import (
	filevaultstore "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
)

func (m Modules) fileService() *files.ProjectService {
	if m.Pool == nil || m.ProjectFileGate == nil {
		return nil
	}
	return &files.ProjectService{Repo: &filevaultstore.ProjectFiles{DB: m.Pool, LockPool: m.fileLocks, LockWriter: workspacestore.LockFileWriter}, Gate: m.ProjectFileGate}
}
