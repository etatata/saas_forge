package creation

import (
	"encoding/json"
	"strings"

	"dianying.local/backend/internal/catalog"
)

// AdmissionAttachmentFact and AdmissionMentionFact are persistence-neutral
// reference facts used by the admission decision. They intentionally do not
// expose filevault rows, SQL handles, or permission conclusions.
type AdmissionAttachmentFact struct {
	ID        string
	Name      string
	State     string
	VersionID string
}

type AdmissionMentionFact struct {
	InputMention
	Name      string
	Available bool
}

// DecodeInputDraft opens a frozen private draft body after the persistence
// adapter has loaded its bytes. Keeping this operation here preserves the
// encryption policy without making the domain depend on database/sql.
func (s *Service) DecodeInputDraft(wid, uid, id, revision string, encrypted []byte) (InputContent, error) {
	if !s.inputsEnabled() {
		return InputContent{}, ErrUnavailable
	}
	raw, err := s.openInput(wid, uid, id, revision, encrypted)
	if err != nil {
		return InputContent{}, err
	}
	var content InputContent
	if err := json.Unmarshal(raw, &content); err != nil {
		return InputContent{}, ErrUnavailable
	}
	return content, nil
}

// BuildAdmissionSummary applies input readiness rules to facts supplied by a
// persistence adapter. The adapter resolves current references in the same
// authorized transaction; this function only evaluates business semantics.
func BuildAdmissionSummary(draft InputDraft, skill catalog.DraftSkill, attachments []AdmissionAttachmentFact, mentions []AdmissionMentionFact) InputSummary {
	out := InputSummary{
		DraftID:                  draft.ID,
		Revision:                 draft.Revision,
		Skill:                    skill,
		Attachments:              []InputAttachmentCheck{},
		Mentions:                 []InputMentionCheck{},
		Issues:                   []InputIssue{},
		PreferencesRequireReview: true,
	}
	issue := func(code, reference string) {
		out.Issues = append(out.Issues, InputIssue{Code: code, ReferenceID: reference})
	}
	if draft.SchemaVersion != 1 || draft.Content == nil {
		issue("draft_unavailable", draft.ID)
		return out
	}
	if strings.TrimSpace(draft.Content.Prompt) == "" {
		issue("prompt_required", "")
	}
	if !skill.Available {
		selected := ""
		if draft.Content.SkillVersionID != nil {
			selected = *draft.Content.SkillVersionID
		}
		issue("skill_unavailable", selected)
	} else {
		if skill.PreferenceSupport != nil {
			out.PreferencesRequireReview = ValidatePreferenceSelection(*draft.Content, *skill.PreferenceSupport) != nil
		}
		profile, err := selectedProductionProfile(*draft.Content, skill)
		if err != nil {
			key := ""
			if draft.Content.ProductionProfileKey != nil {
				key = *draft.Content.ProductionProfileKey
			}
			issue("production_profile_unavailable", key)
		} else {
			out.ProductionProfile = profile
		}
	}
	for _, candidate := range draft.Content.Attachments {
		check := InputAttachmentCheck{ID: candidate.ID, Name: candidate.Name, State: "unavailable"}
		for _, fact := range attachments {
			if fact.ID != candidate.ID {
				continue
			}
			check.State = fact.State
			if candidate.FileVersionID != nil && fact.VersionID == *candidate.FileVersionID {
				check.Name = fact.Name
				check.Ready = fact.State == "ready"
			} else if candidate.FileVersionID != nil {
				check.State = "unavailable"
			}
			break
		}
		if !check.Ready {
			issue("attachment_not_ready", candidate.ID)
		}
		out.Attachments = append(out.Attachments, check)
	}
	for _, candidate := range draft.Content.Mentions {
		check := InputMentionCheck{InputMention: candidate}
		for _, fact := range mentions {
			if fact.InputMention == candidate {
				check.Name, check.Available = fact.Name, fact.Available
				break
			}
		}
		if !check.Available {
			check.Name = ""
			issue("reference_unavailable", candidate.ID)
		}
		out.Mentions = append(out.Mentions, check)
	}
	out.InputReady = len(out.Issues) == 0
	return out
}
