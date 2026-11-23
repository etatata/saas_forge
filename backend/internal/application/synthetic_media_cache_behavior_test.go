package application

import (
	"bytes"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSyntheticMediaCacheGeneratesOnceAcrossConcurrentCallers(t *testing.T) {
	var cache syntheticMediaCache
	var calls atomic.Int32
	const callers = 16
	start := make(chan struct{})
	results := make(chan []byte, callers)
	errorsSeen := make(chan error, callers)
	var group sync.WaitGroup
	for range callers {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			data, err := cache.load("image-a", []string{"ffmpeg", "six-seconds"}, true, func() ([]byte, error) {
				calls.Add(1)
				return []byte("synthetic-mp4"), nil
			})
			results <- data
			errorsSeen <- err
		}()
	}
	close(start)
	group.Wait()
	close(results)
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatal("synthetic generation failed")
		}
	}
	for data := range results {
		if !bytes.Equal(data, []byte("synthetic-mp4")) {
			t.Fatal("caller received different source bytes")
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("generation calls = %d, want 1", got)
	}
}

func TestSyntheticMediaCacheSeparatesImagesAndArgumentBoundaries(t *testing.T) {
	var cache syntheticMediaCache
	var calls int
	for _, tc := range []struct {
		image string
		args  []string
		want  string
	}{
		{"image-a", []string{"ab", "c"}, "first"},
		{"image-b", []string{"ab", "c"}, "second"},
		{"image-a", []string{"a", "bc"}, "third"},
		{"image-a", []string{"ab", "c"}, "first"},
	} {
		data, err := cache.load(tc.image, tc.args, true, func() ([]byte, error) {
			calls++
			return []byte(tc.want), nil
		})
		if err != nil || string(data) != tc.want {
			t.Fatal("image or argument key reused unrelated source bytes")
		}
	}
	if calls != 3 {
		t.Fatalf("generation calls = %d, want 3", calls)
	}
}

func TestSyntheticMediaCacheOwnsStoredBytesAndReturnsIndependentCopies(t *testing.T) {
	var cache syntheticMediaCache
	source := []byte("source")
	generate := func() ([]byte, error) { return source, nil }
	first, err := cache.load("image-a", []string{"ffmpeg"}, true, generate)
	if err != nil {
		t.Fatal("initial generation failed")
	}
	source[0] = 'x'
	if string(first) != "source" {
		t.Fatal("generator retained access to caller bytes")
	}
	first[1] = 'y'
	second, err := cache.load("image-a", []string{"ffmpeg"}, true, generate)
	if err != nil || string(second) != "source" {
		t.Fatal("caller mutation changed the cached input")
	}
}

func TestSyntheticMediaCachePreservesFailureWithoutRetryOrPartialBytes(t *testing.T) {
	var cache syntheticMediaCache
	failure := errors.New("synthetic generation failure")
	var calls int
	generate := func() ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte("partial"), failure
		}
		return []byte("later success"), nil
	}
	for range 2 {
		data, err := cache.load("image-a", []string{"ffmpeg"}, true, generate)
		if !errors.Is(err, failure) || len(data) != 0 {
			t.Error("failed generation became success or exposed partial bytes")
		}
	}
	if calls != 1 {
		t.Fatalf("failed generation retried %d times", calls-1)
	}
}

func TestSyntheticMediaCacheExplicitBypassDoesNotReadOrPopulateCache(t *testing.T) {
	var cache syntheticMediaCache
	var calls int
	generate := func() ([]byte, error) {
		calls++
		return []byte{byte(calls)}, nil
	}
	for _, tc := range []struct {
		enabled bool
		want    byte
	}{{false, 1}, {true, 2}, {false, 3}, {true, 2}} {
		data, err := cache.load("image-a", []string{"ffmpeg"}, tc.enabled, generate)
		if err != nil || !bytes.Equal(data, []byte{tc.want}) {
			t.Fatal("explicit bypass read or populated shared cache")
		}
	}
	if calls != 3 {
		t.Fatalf("generation calls = %d, want 3", calls)
	}
}

func TestSyntheticMediaCacheSettingRejectsAmbiguousMeasurements(t *testing.T) {
	for _, tc := range []struct {
		setting string
		enabled bool
		invalid bool
	}{{"", true, false}, {"true", true, false}, {"false", false, false}, {"off", false, true}, {"TRUE", false, true}} {
		enabled, err := syntheticMediaCacheEnabled(tc.setting)
		if (err != nil) != tc.invalid || (!tc.invalid && enabled != tc.enabled) {
			t.Errorf("cache setting %q: enabled=%t invalid=%t", tc.setting, enabled, err != nil)
		}
	}
}
