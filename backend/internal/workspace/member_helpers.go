package workspace

import (
	"context"
	"crypto/subtle"

	"encoding/base64"

	"errors"
	"strconv"
	"strings"
	"unicode"
)

func validTeamRole(role string) bool     { return ValidRole(role) }
func grantsRole(actor, role string) bool { return CanGrantRole(actor, role) }
func validMutationKey(key string) bool {
	return strings.TrimSpace(key) != "" && len(key) <= 128 && !strings.ContainsFunc(key, unicode.IsControl)
}
func validRevision(v string) bool {
	n, e := strconv.ParseInt(v, 10, 64)
	return e == nil && n >= 0 && strconv.FormatInt(n, 10) == v
}
func (s *Service) teamCursor(scope, cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	parts := strings.Split(cursor, ".")
	if len(parts) != 2 || len(cursor) > 256 {
		return "", ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(raw) != 36 {
		return "", ErrInvalid
	}
	id := string(raw)
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.signature(scope+":"+id))) != 1 {
		return "", ErrInvalid
	}
	return id, nil
}
func (s *Service) nextTeamCursor(scope, id string) *string {
	value := base64.RawURLEncoding.EncodeToString([]byte(id)) + "." + s.signature(scope+":"+id)
	return &value
}
func (s *Service) InviterAllows(ctx context.Context, q Access, issuer, wid, role string) (bool, error) {
	var actorRole string
	err := q.ActiveInviterRole(ctx, issuer, wid, &actorRole)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return grantsRole(actorRole, role), nil
}
