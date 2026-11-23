-- Every companion value must already exist in the immutable revision chain.
-- Never repair, invent, or discard an unmatched historical financial fact.
LOCK TABLE billing_cost_events, billing_cost_revisions, billing_cost_adjustments,
 billing_cost_heads IN ACCESS EXCLUSIVE MODE;

DO $$ BEGIN
 IF EXISTS (
  SELECT 1 FROM billing_cost_revisions r
  FULL JOIN billing_cost_adjustments a ON a.receipt_id=r.id
  WHERE (r.kind='adjustment') IS DISTINCT FROM (a.receipt_id IS NOT NULL)
   OR (a.receipt_id IS NOT NULL AND
    (a.workspace_id,a.event_id,a.previous_revision,a.previous_currency,a.previous_actual,a.reason_code)
    IS DISTINCT FROM
    (r.workspace_id,r.event_id,r.revision-1,r.previous_currency,r.previous_actual,r.reason_code))
 ) OR EXISTS (
  SELECT 1 FROM billing_cost_revisions r
  LEFT JOIN billing_cost_revisions p
   ON p.workspace_id=r.workspace_id AND p.event_id=r.event_id AND p.revision=r.revision-1
  WHERE r.kind='adjustment' AND (r.revision<=1 OR p.id IS NULL OR p.actual_amount IS NULL
   OR (p.currency,p.actual_amount) IS DISTINCT FROM (r.previous_currency,r.previous_actual))
 ) OR EXISTS (
  SELECT 1 FROM billing_cost_events e
  LEFT JOIN (SELECT workspace_id,event_id,count(*) AS total,max(revision) AS last_revision
   FROM billing_cost_revisions GROUP BY workspace_id,event_id) s
   ON s.workspace_id=e.workspace_id AND s.event_id=e.id
  LEFT JOIN billing_cost_heads h ON h.workspace_id=e.workspace_id AND h.event_id=e.id
  LEFT JOIN billing_cost_revisions r
   ON r.workspace_id=h.workspace_id AND r.event_id=h.event_id AND r.id=h.receipt_id
  WHERE s.total IS NULL OR s.total<>s.last_revision
   OR h.revision IS DISTINCT FROM s.last_revision
   OR r.revision IS DISTINCT FROM s.last_revision
 ) THEN
  RAISE EXCEPTION 'COST_ADJUSTMENT_CONSOLIDATION_REQUIRED';
 END IF;
END $$;

-- The derived key does not change receipt JSON or any original revision value.
-- MATCH SIMPLE skips observations; the explicit shape rejects partial NULLs
-- on adjustments before they could bypass the source foreign key.
ALTER TABLE billing_cost_revisions
 ADD COLUMN previous_revision bigint GENERATED ALWAYS AS
  (CASE WHEN kind='adjustment' THEN revision-1 ELSE NULL END) STORED,
 ADD CONSTRAINT billing_cost_adjustment_previous_shape CHECK (
  (kind='observation' AND previous_revision IS NULL AND previous_currency IS NULL AND previous_actual IS NULL)
  OR (kind='adjustment' AND previous_revision IS NOT NULL AND previous_revision>0
   AND previous_currency IS NOT NULL AND previous_actual IS NOT NULL)
 ),
 ADD CONSTRAINT billing_cost_adjustment_previous_fact
  FOREIGN KEY(workspace_id,event_id,previous_revision,previous_currency,previous_actual)
  REFERENCES billing_cost_revisions(workspace_id,event_id,revision,currency,actual_amount);

-- The existing insertion guard still checks the source document, consecutive
-- revisions and observation/adjustment transitions. Only companion duplication
-- is removed; head completeness and all immutable-history guards remain.
CREATE OR REPLACE FUNCTION billing_cost_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wid uuid;eid uuid;n bigint;max_revision bigint;current_revision bigint;
BEGIN
 wid:=NEW.workspace_id;
 IF TG_TABLE_NAME='billing_cost_events' THEN eid:=NEW.id; ELSE eid:=NEW.event_id; END IF;
 SELECT count(*),max(revision) INTO n,max_revision FROM billing_cost_revisions WHERE workspace_id=wid AND event_id=eid;
 SELECT revision INTO current_revision FROM billing_cost_heads WHERE workspace_id=wid AND event_id=eid;
 IF n=0 OR current_revision IS NULL OR current_revision<>max_revision OR n<>max_revision THEN RAISE EXCEPTION 'COST_INCOMPLETE_HEAD'; END IF;
 RETURN NULL;
END $$;

-- Deliberately no CASCADE: unknown dependencies must stop this whole migration.
DROP TABLE billing_cost_adjustments;
