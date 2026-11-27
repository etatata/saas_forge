package ai

import "saasforge.local/backend/internal/kernel"

// M1VideoSeconds plans the currently enabled native request shape. Editing
// timelines may use milliseconds, but M1 neither pads nor rounds those facts.
// Explicit clip-to-request mappings belong to a separately versioned compiler.
func M1VideoSeconds(durationMS int64) (int, error) {
	if durationMS < 2000 || durationMS > 15000 || durationMS%1000 != 0 {
		return 0, kernel.ErrInvalid
	}
	return int(durationMS / 1000), nil
}
