package workflow

import (
	"slices"
	"strconv"
)

// ProductionScope is frozen on the original storyboard command. Shot indices
// continue to refer to the original confirmed storyboard and billing unit.
type ProductionScope struct {
	UnitID         string `json:"unitId"`
	WindowMS       int64  `json:"windowMs"`
	DurationMS     int64  `json:"durationMs"`
	FirstEndMS     int64  `json:"firstEndMs"`
	FirstShotCount int    `json:"firstShotCount"`
}

func (s ProductionScope) IsSample() bool { return s.FirstEndMS < s.DurationMS }

func (s ProductionScope) valid(unit string) bool {
	return s == (ProductionScope{}) ||
		(s.UnitID == unit && s.FirstShotCount > 0 && s.FirstEndMS > 0 &&
			s.FirstEndMS <= s.WindowMS && s.FirstEndMS <= s.DurationMS &&
			(s.DurationMS > s.WindowMS || s.FirstEndMS == s.DurationMS))
}

const SampleComposeNode = "compose_sample"

func (s ProductionScope) admitsDAG(p DAGPlan) bool {
	if s == (ProductionScope{}) {
		return !slices.ContainsFunc(p.Nodes, func(node DAGNodeSpec) bool { return node.Key == SampleComposeNode })
	}
	if len(p.Nodes) != s.FirstShotCount+1 {
		return false
	}
	composeKey := "compose"
	if s.IsSample() {
		composeKey = SampleComposeNode
	}
	keys := make([]string, s.FirstShotCount)
	for i := range keys {
		keys[i] = "video_" + strconv.Itoa(i)
	}
	for _, node := range p.Nodes {
		if node.Key == composeKey {
			if node.Kind != "compose" || len(node.Parents) != len(keys) {
				return false
			}
			for _, key := range keys {
				if !slices.Contains(node.Parents, key) {
					return false
				}
			}
		} else if node.Kind != "video" || len(node.Parents) != 0 || !slices.Contains(keys, node.Key) {
			return false
		}
	}
	return true
}
