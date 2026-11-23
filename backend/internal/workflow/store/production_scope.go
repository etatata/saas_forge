package workflowstore

import (
	"encoding/json"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type productionScopeScanner workflow.ProductionScope

func (s *productionScopeScanner) Scan(src any) error {
	if src == nil {
		return nil
	}
	raw, ok := src.([]byte)
	if !ok {
		return kernel.ErrConflict
	}
	return json.Unmarshal(raw, s)
}
