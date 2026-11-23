package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

func profileReceiptKey(keys []string) (string, error) {
	if len(keys) == 0 {
		return "", nil
	}
	if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 128 || strings.ContainsFunc(keys[0], unicode.IsControl) {
		return "", identity.ErrInvalid
	}
	return keys[0], nil
}
func readProfileReceipt(ctx context.Context, tx Store, session identity.Session, wid, operation, key string, payload []byte) ([]byte, error) {
	if key == "" {
		return nil, nil
	}
	digest := sha256.Sum256(payload)
	var hash string
	var data []byte
	err := tx.FindReceipt(ctx, wid, session.UserID, operation, key, &hash, &data)
	if errors.Is(err, facts.ErrAbsent) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hash != hex.EncodeToString(digest[:]) {
		return nil, identity.ErrConflict
	}
	return data, nil
}
func saveProfileReceipt(ctx context.Context, tx Store, session identity.Session, wid, operation, key string, payload []byte, response any) error {
	if key == "" {
		return nil
	}
	digest := sha256.Sum256(payload)
	data, err := json.Marshal(response)
	if err != nil {
		return err
	}
	_, err = tx.InsertReceipt(ctx, wid, session.UserID, operation, key, hex.EncodeToString(digest[:]), data)
	return err
}
