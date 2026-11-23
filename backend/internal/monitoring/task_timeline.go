package monitoring

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type TaskTimeline struct {
	Task            TaskSummary                  `json:"task"`
	Events          []creation.TaskTimelineEvent `json:"events"`
	ReadAt          time.Time                    `json:"readAt"`
	NextCursor      *string                      `json:"nextCursor"`
	AttemptsVisible bool                         `json:"attemptsVisible"`
}

type taskTimelineCursor struct {
	ActorID string
	TaskID  string
	After   creation.TaskTimelinePosition
}

func (s *Tasks) ReadTimeline(ctx context.Context, id, cursor string, limit int) (TaskTimeline, error) {
	if s == nil || s.within == nil {
		return TaskTimeline{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var page TaskTimeline
	err := s.within(ctx, permissions.VideoTaskRead, func(reader TaskReader) error {
		if !resourceID.MatchString(id) || limit < 1 || limit > 100 || len(cursor) > 1024 {
			return kernel.ErrInvalid
		}
		var after *creation.TaskTimelinePosition
		if cursor != "" {
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			var decoded taskTimelineCursor
			if err != nil || json.Unmarshal(raw, &decoded) != nil || decoded.ActorID != s.actorID || decoded.TaskID != id ||
				decoded.After.RecordedAt.IsZero() || decoded.After.Kind == "" || !resourceID.MatchString(decoded.After.ID) {
				return kernel.ErrInvalid
			}
			after = &decoded.After
		}
		var err error
		page, err = reader.ReadTaskTimeline(ctx, id, after, limit+1)
		if err != nil {
			return err
		}
		if len(page.Events) > limit {
			page.Events = page.Events[:limit]
			raw, err := json.Marshal(taskTimelineCursor{s.actorID, id, page.Events[limit-1].TaskTimelinePosition})
			if err != nil {
				return err
			}
			encoded := base64.RawURLEncoding.EncodeToString(raw)
			page.NextCursor = &encoded
		}
		return nil
	})
	return page, err
}
