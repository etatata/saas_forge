package facts

import (
	"encoding/json"
	"errors"
)

// ExecutionSelection names immutable published versions. It carries logical
// account metadata only; credentials stay in the trusted runtime assembly.
type ExecutionSelection struct {
	CapabilityID, CapabilityVersionID, CapabilityCode string
	TierID, TierVersionID                             string
	AssignmentID, AssignmentVersionID                 string
	RouteID, RouteVersionID                           string
	Provider, Model, AccountRef, Region               string
}

// These are verified declarative constraints, never arbitrary provider params.
type ChoiceConstraint struct {
	State  string   `json:"state"`
	Values []string `json:"values,omitempty"`
}
type NumberConstraint struct {
	State  string `json:"state"`
	Min    int    `json:"min,omitempty"`
	Max    int    `json:"max,omitempty"`
	Values []int  `json:"values,omitempty"`
}
type ImageSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}
type SizeConstraint struct {
	State  string      `json:"state"`
	Values []ImageSize `json:"values,omitempty"`
}
type ExecutionConstraints struct {
	Version      int              `json:"version"`
	Modes        ChoiceConstraint `json:"modes"`
	AspectRatios ChoiceConstraint `json:"aspectRatios"`
	Resolutions  ChoiceConstraint `json:"resolutions"`
	Sizes        SizeConstraint   `json:"sizes"`
	Seconds      NumberConstraint `json:"seconds"`
	PromptBytes  NumberConstraint `json:"promptBytes"`
	OutputTokens NumberConstraint `json:"outputTokens"`
}
type ExecutionConstraintSnapshot struct {
	Selection              ExecutionSelection
	VerificationID, Digest string
	Constraints            ExecutionConstraints
}

var ErrExecutionUnknown = errors.New("execution constraints unknown")
var ErrExecutionStopped = errors.New("execution emergency stopped")

type ExecutionConstraintSource struct {
	Selection                ExecutionSelection
	VerificationID           string
	CapabilitySpec, TierSpec json.RawMessage
}
