package platformconfig

import (
	"strconv"

	"dianying.local/backend/internal/kernel"
)

type InactivityTiming struct {
	TimeoutVersion, ReminderVersion int64
	TimeoutHours, ReminderHours     int64
}

func (s OperationParameterSnapshot) InactivityTiming() (InactivityTiming, error) {
	timeoutVersion, timeoutHours, err := s.inactivityParameter("user_inactive_timeout_hours")
	if err != nil {
		return InactivityTiming{}, err
	}
	reminderVersion, reminderHours, err := s.inactivityParameter("user_inactive_reminder_hours")
	if err != nil {
		return InactivityTiming{}, err
	}
	if reminderHours >= timeoutHours {
		return InactivityTiming{}, kernel.ErrConflict
	}
	return InactivityTiming{TimeoutVersion: timeoutVersion, ReminderVersion: reminderVersion, TimeoutHours: timeoutHours, ReminderHours: reminderHours}, nil
}

func (s OperationParameterSnapshot) inactivityParameter(key string) (int64, int64, error) {
	p := s[key]
	version, err := strconv.ParseInt(p.Version, 10, 32)
	if err != nil || version < 1 || ValidateParameter(key, p.Value) != nil {
		return 0, 0, kernel.ErrConflict
	}
	hours, err := Number(p.Value)
	return version, int64(hours), err
}
