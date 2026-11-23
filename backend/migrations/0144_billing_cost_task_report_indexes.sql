-- Report lookups start with the selected billing units and allocation participants.
CREATE INDEX billing_cost_events_unit_report ON billing_cost_events(workspace_id,unit_id,occurred_at,id);
CREATE INDEX billing_cost_shares_task_report ON billing_cost_allocation_shares(workspace_id,task_id,event_id,allocation_id);
