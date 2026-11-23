package creation

import (
	"context"
	"time"
)

type TaskTimelinePosition struct {
	RecordedAt time.Time `json:"recordedAt"`
	Kind       string    `json:"kind"`
	ID         string    `json:"id"`
}

// TaskTimelineEvent contains only safe links and states from task-owned facts.
type TaskTimelineEvent struct {
	TaskTimelinePosition
	OccurredAt     time.Time               `json:"occurredAt"`
	RunID          string                  `json:"runId,omitempty"`
	JobID          string                  `json:"jobId,omitempty"`
	ScopeID        string                  `json:"scopeId,omitempty"`
	Phase          string                  `json:"phase,omitempty"`
	Status         string                  `json:"status,omitempty"`
	ReasonCode     string                  `json:"reasonCode,omitempty"`
	ConfirmationID string                  `json:"confirmationId,omitempty"`
	WorkVersionID  string                  `json:"workVersionId,omitempty"`
	ItemKey        string                  `json:"itemKey,omitempty"`
	Cycle          string                  `json:"cycle,omitempty"`
	Revision       string                  `json:"revision,omitempty"`
	AttemptNumber  string                  `json:"attemptNumber,omitempty"`
	Storyboard     *TaskTimelineStoryboard `json:"storyboard,omitempty"`
}

type TaskTimelineStoryboard struct {
	Shots       []TaskTimelineShot       `json:"shots"`
	AudioTracks []TaskTimelineAudioTrack `json:"audioTracks"`
}

type TaskTimelineShot struct {
	ID      string `json:"id"`
	StartMS string `json:"startMs"`
	EndMS   string `json:"endMs"`
}

type TaskTimelineAudioTrack struct {
	ID       string `json:"id"`
	StartMS  string `json:"startMs"`
	EndMS    string `json:"endMs"`
	OffsetMS string `json:"offsetMs"`
	Role     string `json:"role,omitempty"`
}

type TaskTimelineFacts struct {
	Task   TaskMetadata
	Events []TaskTimelineEvent
	ReadAt time.Time
}

type TaskTimelineQueries interface {
	ReadTaskTimeline(context.Context, string, *TaskTimelinePosition, int, bool) (TaskTimelineFacts, error)
}
