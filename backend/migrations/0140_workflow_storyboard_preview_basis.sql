-- New production confirmations retain the exact preview used at release.
-- Historical releases keep their existing storyboard snapshots and receipts.
ALTER TABLE workflow_storyboard_releases
 ADD COLUMN preview_basis jsonb,
 ADD CONSTRAINT workflow_storyboard_preview_basis_object CHECK (
  preview_basis IS NULL OR jsonb_typeof(preview_basis) = 'object'
 );
