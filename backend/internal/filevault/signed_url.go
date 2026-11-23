package filevault

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"
)

func SignedURL(endpoint, objectKey, secret string, now time.Time, lifetime time.Duration) string {
	expires := now.Add(lifetime).Unix()
	message := fmt.Sprintf("%s:%d", objectKey, expires)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(message))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("%s/%s?expires=%d&signature=%s", endpoint, objectKey, expires, signature)
}
