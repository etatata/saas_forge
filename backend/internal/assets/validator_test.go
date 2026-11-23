package assets

import (
	"os"
	"testing"
)

func mediaImage(t *testing.T) string {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("TEST_MEDIA_IMAGE not set; run scripts/test-database.sh")
	}
	return image
}
