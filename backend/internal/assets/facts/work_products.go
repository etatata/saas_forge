package facts

import "encoding/json"

// WorkProductPair links an immutable adoption to the currently locked product version.
type WorkProductPair struct {
	ProfileID, SnapshotID, CurrentVersionID string
	Snapshot, Current                       json.RawMessage
}
