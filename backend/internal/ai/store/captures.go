package aistore

import (
	"context"

	"saasforge.local/backend/internal/ai"
)

func (s *Store) InsertCapture(ctx context.Context, e ai.Evidence, r ai.CaptureRecord) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ai_evidence_captures(id,workspace_id,attempt_id,evidence_id,state,reason,key_id,original_bytes,stored_bytes,digest,segment_count) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, r.ID, e.WorkspaceID, e.AttemptID, e.ID, r.State, r.Reason, r.KeyID, r.OriginalBytes, r.StoredBytes, r.Digest, len(r.Segments))
	if err != nil {
		return err
	}
	for _, part := range r.Segments {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO ai_evidence_objects(capture_id,number,plain_bytes,nonce,ciphertext) VALUES($1,$2,$3,$4,$5)`, r.ID, part.Number, part.PlainBytes, part.Nonce, part.Ciphertext)
		if err != nil {
			return err
		}
	}
	return nil
}

var _ ai.CaptureStore = (*Store)(nil)
