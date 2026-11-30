package admin

import (
	"time"

	"saasforge.local/backend/internal/platformconfig"
)

// The manager returns redacted payloads. Keep lifecycle receipts and other
// internal version fields outside the HTTP representation.
type platformConfigVersion struct {
	Namespace     string         `json:"namespace"`
	Revision      int64          `json:"revision"`
	SchemaVersion int            `json:"schemaVersion"`
	State         string         `json:"state"`
	Payload       map[string]any `json:"payload"`
	ActorID       *string        `json:"actorId"`
	Reason        string         `json:"reason"`
	CreatedAt     time.Time      `json:"createdAt"`
	PublishedAt   *time.Time     `json:"publishedAt,omitempty"`
}

func configVersionResponse(v platformconfig.Version) platformConfigVersion {
	resp := platformConfigVersion{
		Namespace: v.Namespace, Revision: v.Revision, SchemaVersion: v.SchemaVersion,
		State: v.State, Payload: v.Payload, Reason: v.Reason, CreatedAt: v.CreatedAt, PublishedAt: v.PublishedAt,
	}
	if v.ActorID != "" {
		resp.ActorID = &v.ActorID
	}
	return resp
}
