package workspace

import (
	"crypto/subtle"

	"encoding/base64"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func consoleReason(reason string, required bool) (string, error) {
	reason = strings.TrimSpace(reason)
	if !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > 200 || strings.ContainsFunc(reason, unicode.IsControl) || (required && reason == "") {
		return "", ErrInvalid
	}
	return reason, nil
}
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	first, _ := utf8.DecodeRuneInString(email)
	return string(first) + "***" + email[at:]
}
func (s *Service) encodeAdminCursor(scope string, at time.Time, id string) *string {
	body := strconv.FormatInt(at.UnixMicro(), 10) + ":" + id
	cursor := base64.RawURLEncoding.EncodeToString([]byte(body)) + "." + s.signature("console-cursor:"+scope+":"+body)
	return &cursor
}
func (s *Service) decodeAdminCursor(scope, cursor string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	parts := strings.Split(cursor, ".")
	if len(parts) != 2 || len(cursor) > 256 {
		return time.Time{}, "", ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.signature("console-cursor:"+scope+":"+string(raw)))) != 1 {
		return time.Time{}, "", ErrInvalid
	}
	micros, id, ok := strings.Cut(string(raw), ":")
	n, err := strconv.ParseInt(micros, 10, 64)
	if !ok || err != nil || !validID(id) {
		return time.Time{}, "", ErrInvalid
	}
	return time.UnixMicro(n).UTC(), id, nil
}
