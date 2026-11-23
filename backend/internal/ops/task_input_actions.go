package ops

import "time"

type TaskInputTarget struct {
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	TaskID      string `json:"taskId"`
}

type TaskInputCommand struct {
	ActionID     string `json:"actionId"`
	RequestID    string `json:"requestId,omitempty"`
	SubmissionID string `json:"submissionId,omitempty"`
	Revision     int64  `json:"revision"`
	Text         string `json:"text,omitempty"`
	Decision     string `json:"decision,omitempty"`
}

type TaskInputAction struct {
	TaskInputTarget
	TaskInputCommand
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	ActorID     string     `json:"-"`
	RecipientID string     `json:"-"`
	RecordedAt  time.Time  `json:"recordedAt"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
}

type TaskInputSupplement struct {
	TaskInputTarget
	Status      string           `json:"status"`
	Revision    int64            `json:"revision"`
	ExpiresAt   *time.Time       `json:"expiresAt,omitempty"`
	Request     *TaskInputAction `json:"request,omitempty"`
	Submission  *TaskInputAction `json:"submission,omitempty"`
	Review      *TaskInputAction `json:"review,omitempty"`
	CanRequest  bool             `json:"canRequest"`
	CanSubmit   bool             `json:"canSubmit"`
	CanReview   bool             `json:"canReview"`
	CanGetQuote bool             `json:"canGetQuote"`
}
