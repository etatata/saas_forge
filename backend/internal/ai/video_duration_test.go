package ai

import (
	"errors"
	"math"
	"testing"

	"saasforge.local/backend/internal/kernel"
)

func TestM1VideoSecondsRequiresExactSupportedNativeDuration(t *testing.T) {
	for _, ms := range []int64{-1, 0, 1000, 1500, 1999, 2500, 15001, math.MaxInt64} {
		if seconds, err := M1VideoSeconds(ms); !errors.Is(err, kernel.ErrInvalid) || seconds != 0 {
			t.Fatalf("unsupported %d ms: seconds=%d error=%v", ms, seconds, err)
		}
	}
	for _, seconds := range []int{2, 3, 6, 15} {
		if actual, err := M1VideoSeconds(int64(seconds) * 1000); err != nil || actual != seconds {
			t.Fatalf("supported %d s: seconds=%d error=%v", seconds, actual, err)
		}
	}
}
