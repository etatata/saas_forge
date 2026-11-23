package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync"
	"testing"

	"dianying.local/backend/internal/testutil"
)

type syntheticMediaKey struct {
	image, arguments string
}

// The cache owns only fixed synthetic input bytes, never domain state, media
// validation results, publication facts or authorization decisions.
type syntheticMediaCache struct {
	mu      sync.Mutex
	entries map[syntheticMediaKey]func() ([]byte, error)
}

func (c *syntheticMediaCache) load(image string, args []string, enabled bool, generate func() ([]byte, error)) ([]byte, error) {
	owned := func() ([]byte, error) {
		data, err := generate()
		if err != nil {
			return nil, err
		}
		return bytes.Clone(data), nil
	}
	if !enabled {
		return owned()
	}
	// JSON preserves argument boundaries; []string cannot fail to encode.
	arguments, _ := json.Marshal(args)
	key := syntheticMediaKey{image: image, arguments: string(arguments)}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[syntheticMediaKey]func() ([]byte, error))
	}
	entry := c.entries[key]
	if entry == nil {
		// Retain failures too: a later caller must not silently retry a failed
		// input preparation and turn the same run into an apparent success.
		entry = sync.OnceValues(owned)
		c.entries[key] = entry
	}
	c.mu.Unlock()
	data, err := entry()
	return bytes.Clone(data), err
}

func syntheticMediaCacheEnabled(setting string) (bool, error) {
	switch setting {
	case "", "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("TEST_SYNTHETIC_MEDIA_CACHE must be true or false")
	}
}

var syntheticVideoInputs syntheticMediaCache

func syntheticBlueVideo(t *testing.T, image string) ([]byte, error) {
	t.Helper()
	return syntheticBlueVideoDuration(t, image, "6")
}

func syntheticBlueVideoDuration(t *testing.T, image, duration string) ([]byte, error) {
	t.Helper()
	finish := testutil.FixturePhase(t, "media.input")
	defer finish()
	enabled, err := syntheticMediaCacheEnabled(os.Getenv("TEST_SYNTHETIC_MEDIA_CACHE"))
	if err != nil {
		return nil, err
	}
	args := []string{"ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=30", "-t", duration, "-an", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1"}
	return syntheticVideoInputs.load(image, args, enabled, func() ([]byte, error) {
		finishGeneration := testutil.FixturePhase(t, "media.generate")
		defer finishGeneration()
		command := []string{"run", "--rm", "--pull=never", "--network=none", "--read-only", image}
		return exec.Command("docker", append(command, args...)...).Output()
	})
}
