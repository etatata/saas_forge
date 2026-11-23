package filevault

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"
)

var ErrUnauthorizedObject = fmt.Errorf("object does not belong to workspace")

func SignedURL(endpoint, objectKey, secret string, now time.Time, lifetime time.Duration) string {
	expires := now.Add(lifetime).Unix()
	message := fmt.Sprintf("%s:%d", objectKey, expires)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(message))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("%s/%s?expires=%d&signature=%s", endpoint, objectKey, expires, signature)
}

func WorkspaceSignedURL(endpoint, workspaceID, objectKey, secret string, now time.Time, lifetime time.Duration) (string, error) {
	if !OwnsWorkspaceKey(workspaceID, objectKey) {
		return "", ErrUnauthorizedObject
	}
	return SignedURL(endpoint, objectKey, secret, now, lifetime), nil
}
