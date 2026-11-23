-- A consumer scans immutable source positions, then locks only the one chosen
-- task. Keep the scan bounded and independent of mutable task status ordering.
CREATE INDEX creation_notification_scan ON creation_task_outcome_outbox(occurred_at,event_id);
