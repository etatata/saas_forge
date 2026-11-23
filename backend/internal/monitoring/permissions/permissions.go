// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	VideoTaskRead = "video_task.read"
	AICallRead    = "ai_call.read"
	AIPayloadRead = "ai_payload.read"
	CostRead      = "cost.read"
	Export        = "task_monitor.export"
)

func All() []string { return []string{VideoTaskRead, AICallRead, AIPayloadRead, CostRead, Export} }
