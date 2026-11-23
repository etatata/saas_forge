package creation

import "dianying.local/backend/internal/kernel"

// RequireMarketingQuote validates an existing task for a new marketing quote.
// Recovery of a failed task has a separate policy and is not authorized here.
func (task TaskIdentity) RequireMarketingQuote(projectID string) error {
	if task.ProjectRef != projectID {
		return kernel.ErrNotFound
	}
	if task.CoveredRepair || (task.Kind != "single" && task.Kind != "batch_parent") || task.WorkflowType != "marketing_video" {
		return kernel.ErrConflict
	}
	switch task.Status {
	case "awaiting_input", "succeeded", "failed", "canceled", "user_not_continued":
		return kernel.ErrConflict
	}
	if task.SkillVersionID == "" {
		return ErrUnavailable
	}
	return nil
}
