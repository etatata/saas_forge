package media

import "regexp"

var assessmentRef = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
var objectiveAssessmentReasons = map[string]bool{"PRODUCT_MISMATCH": true, "PRICE_MISMATCH": true, "BRAND_MISMATCH": true, "TEXT_MISMATCH": true, "AUDIO_VIDEO_MISMATCH": true, "TRUNCATED_CONTENT": true}

func IsObjectiveAssessmentReason(reason string) bool {
	return objectiveAssessmentReasons[reason]
}

func assessmentReason(stream, state, reason string) (string, bool) {
	switch stream {
	case TechnicalStream:
		if state == "succeeded" && reason == "SPEC_CONFIRMED" {
			return "technical", true
		}
		if state == "failed" && (reason == "SPEC_MISMATCH" || reason == "UNDECODABLE_OUTPUT" || reason == "TIMELINE_MISMATCH") {
			return "technical", true
		}
	case MachineReviewStream, ManualReviewStream:
		if state == "pending" && stream == MachineReviewStream && reason == "REVIEW_REQUESTED" {
			return "policy", true
		}
		if state == "passed" && reason == "POLICY_CONFIRMED" {
			return "policy", true
		}
		if state == "rejected" && reason == "POLICY_REJECTED" {
			return "policy", true
		}
		if state == "unavailable" && stream == MachineReviewStream && reason == "SERVICE_UNAVAILABLE" {
			return "unavailable", true
		}
	case QualityStream:
		if state == "passed" && reason == "CONFIRMED_FACTS_MATCH" {
			return "objective", true
		}
		if state == "defect" && IsObjectiveAssessmentReason(reason) {
			return "objective", true
		}
	case AcceptanceStream:
		if state == "accepted" && reason == "EXPLICIT_ACCEPTANCE" {
			return "confirmed", true
		}
		if (state == "needs_repair" || state == "declined") && IsObjectiveAssessmentReason(reason) {
			return "objective", true
		}
		if state == "needs_repair" && reason == "CREATIVE_CHANGE_REQUESTED" {
			return "subjective", true
		}
		if state == "declined" && (reason == "SUBJECTIVE_PREFERENCE" || reason == "NOT_ADOPTED") {
			return "subjective", true
		}
	}
	return "", false
}
