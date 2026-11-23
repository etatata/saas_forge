package main

import (
	"context"
	"errors"
	"os"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/telemetry"
)

var notificationProcessKeys = []string{"NOTIFICATION_POLL_INTERVAL", "NOTIFICATION_DATABASE_TIMEOUT", "NOTIFICATION_SHUTDOWN_TIMEOUT"}

func configuredNotificationQueue(runtime *identityruntime.Runtime, logger telemetry.Logger) (notificationQueue, error) {
	configured := false
	for _, key := range notificationProcessKeys {
		if os.Getenv(key) != "" {
			configured = true
		}
	}
	if !configured {
		return nil, nil
	}
	if runtime == nil || runtime.Transactions.DB == nil {
		return nil, application.ErrNotificationWorker
	}
	config, err := notificationWorkerConfigFromEnv()
	if err != nil {
		return nil, err
	}
	backend := application.NewTaskNotifications(runtime.Transactions).WithTaskWaitReleaseSweep(config.PollInterval)
	worker := &application.NotificationWorker{Backend: backend, Config: config, Observe: func(event application.NotificationWorkerEvent) {
		var fields map[string]string
		if event.ErrorKind != "" {
			fields = map[string]string{"error_kind": event.ErrorKind}
		}
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: event.Event, Outcome: event.Outcome, Fields: fields})
	}}
	if err := worker.Validate(); err != nil {
		return nil, err
	}
	return worker, nil
}
func notificationWorkerConfigFromEnv() (application.NotificationWorkerConfig, error) {
	var out application.NotificationWorkerConfig
	for key, destination := range map[string]*time.Duration{"NOTIFICATION_POLL_INTERVAL": &out.PollInterval, "NOTIFICATION_DATABASE_TIMEOUT": &out.DatabaseTimeout, "NOTIFICATION_SHUTDOWN_TIMEOUT": &out.ShutdownTimeout} {
		value, err := time.ParseDuration(os.Getenv(key))
		if err != nil || value <= 0 {
			return application.NotificationWorkerConfig{}, errors.New("notification worker requires explicit finite process configuration")
		}
		*destination = value
	}
	return out, nil
}
