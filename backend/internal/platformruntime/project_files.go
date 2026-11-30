package platformruntime

import (
	filevaultstore "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
)

func (m Modules) fileService() *files.ProjectService {
	if m.Pool == nil || m.ProjectFileGate == nil {
		return nil
	}
	return &files.ProjectService{Repo: &filevaultstore.ProjectFiles{DB: m.Pool}, Gate: m.ProjectFileGate}
}
