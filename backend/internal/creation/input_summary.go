package creation

import (
	"context"
	"errors"
	"strconv"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

type InputAttachmentCheck struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	Ready bool   `json:"ready"`
}
type InputMentionCheck struct {
	InputMention
	Name      string `json:"name"`
	Available bool   `json:"available"`
}
type InputIssue struct {
	Code        string `json:"code"`
	ReferenceID string `json:"referenceId"`
}
type InputSummary struct {
	ProductionProfile        *ProductionProfileSource `json:"productionProfile,omitempty"`
	DraftID                  string                   `json:"draftId"`
	Revision                 string                   `json:"revision"`
	Skill                    catalog.DraftSkill       `json:"skill"`
	Attachments              []InputAttachmentCheck   `json:"attachments"`
	Mentions                 []InputMentionCheck      `json:"mentions"`
	Issues                   []InputIssue             `json:"issues"`
	InputReady               bool                     `json:"inputReady"`
	GenerationAllowed        bool                     `json:"generationAllowed"`
	PreferencesRequireReview bool                     `json:"preferencesRequireReview"`
}

// SummarizeInput 只检查当前修订和引用，不受理、不收费。
func (s *Service) SummarizeInput(ctx context.Context, session identity.Session, wid, id, revision string) (InputSummary, error) {
	var out InputSummary
	err := s.withInputs(ctx, session, wid, func(store InputStore) error {
		source, err := s.ResolveInputSource(ctx, store, session, wid, id, revision, false)
		out = source.Summary
		return err
	})
	return out, err
}

// ResolveInputSource 在同一事务内读取原始事实；修订与可用性均由领域判定。
func (s *Service) ResolveInputSource(ctx context.Context, store InputStore, session identity.Session, wid, id, revision string, lock bool) (AdmissionSource, error) {
	parsed, err := strconv.ParseInt(revision, 10, 64)
	if !draftID.MatchString(id) || err != nil || parsed < 1 || strconv.FormatInt(parsed, 10) != revision {
		return AdmissionSource{}, identity.ErrInvalid
	}
	draft, err := s.loadInput(ctx, store, session.UserID, wid, id, lock)
	if err != nil {
		return AdmissionSource{}, err
	}
	if draft.Revision != revision || draft.SchemaVersion != 1 || draft.Content == nil {
		return AdmissionSource{}, identity.ErrConflict
	}
	selected := ""
	if draft.Content.SkillVersionID != nil {
		selected = *draft.Content.SkillVersionID
	}
	skill, err := store.ReadSkill(ctx, selected)
	if err != nil {
		return AdmissionSource{}, err
	}
	attachments := []AdmissionAttachmentFact{}
	for _, candidate := range draft.Content.Attachments {
		fact := AdmissionAttachmentFact{ID: candidate.ID, Name: candidate.Name, State: "not_uploaded"}
		if candidate.UploadID != nil {
			file, err := store.ReadAttachment(ctx, wid, *candidate.UploadID)
			if errors.Is(err, identity.ErrNotFound) {
				fact.State = "unavailable"
			} else if err != nil {
				return AdmissionSource{}, err
			} else {
				fact.Name, fact.State, fact.VersionID = file.Name, file.State, file.VersionID
			}
		}
		attachments = append(attachments, fact)
	}
	mentions := []AdmissionMentionFact{}
	for _, candidate := range draft.Content.Mentions {
		name, available, err := store.ReadMention(ctx, wid, candidate)
		if err != nil {
			return AdmissionSource{}, err
		}
		mentions = append(mentions, AdmissionMentionFact{InputMention: candidate, Name: name, Available: available})
	}
	return AdmissionSource{Draft: draft, Summary: BuildAdmissionSummary(draft, skill, attachments, mentions)}, nil
}
