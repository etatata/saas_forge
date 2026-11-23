-- A historical quote without a stage identity cannot invent one on migration.
CREATE UNIQUE INDEX billing_confirmed_intent_once
 ON billing_units(workspace_id,(quote_snapshot->>'confirmationId'))
 WHERE quote_status='confirmed' AND quote_snapshot->>'confirmationId' IS NOT NULL;
