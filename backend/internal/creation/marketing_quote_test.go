package creation

import (
	"errors"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestMarketingQuoteTaskEligibilityKeepsActionSpecificBoundaries(t *testing.T) {
	base := TaskIdentity{ProjectRef: "project", Kind: "single", Status: "awaiting_confirmation", WorkflowType: "marketing_video", SkillVersionID: "frozen-skill"}
	for _, tt := range []struct {
		name   string
		change func(*TaskIdentity)
		want   error
	}{
		{"current marketing task", func(*TaskIdentity) {}, nil},
		{"other project", func(task *TaskIdentity) { task.ProjectRef = "other" }, kernel.ErrNotFound},
		{"covered repair", func(task *TaskIdentity) { task.CoveredRepair = true }, kernel.ErrConflict},
		{"batch parent", func(task *TaskIdentity) { task.Kind = "batch_parent" }, nil},
		{"other workflow", func(task *TaskIdentity) { task.WorkflowType = "other" }, kernel.ErrConflict},
		{"awaiting requested input", func(task *TaskIdentity) { task.Status = "awaiting_input" }, kernel.ErrConflict},
		{"succeeded", func(task *TaskIdentity) { task.Status = "succeeded" }, kernel.ErrConflict},
		{"failed", func(task *TaskIdentity) { task.Status = "failed" }, kernel.ErrConflict},
		{"canceled", func(task *TaskIdentity) { task.Status = "canceled" }, kernel.ErrConflict},
		{"not continued", func(task *TaskIdentity) { task.Status = "user_not_continued" }, kernel.ErrConflict},
		{"missing frozen skill", func(task *TaskIdentity) { task.SkillVersionID = "" }, ErrUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			task := base
			tt.change(&task)
			if err := task.RequireMarketingQuote("project"); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}
