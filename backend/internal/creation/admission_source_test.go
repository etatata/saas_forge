package creation

import (
	"testing"

	"dianying.local/backend/internal/catalog"
)

func TestBuildAdmissionSummaryUsesPersistedReferenceFacts(t *testing.T) {
	version := "11111111-1111-1111-1111-111111111111"
	draft := InputDraft{
		InputDraftMetadata: InputDraftMetadata{ID: "draft", Revision: "2", SchemaVersion: 1},
		Content: &InputContent{
			Prompt:         "营销视频",
			SkillVersionID: &version,
			Attachments:    []InputAttachment{{ID: "asset", Name: "原图", FileVersionID: &version}},
			Mentions:       []InputMention{{Kind: "product", ID: "product", VersionID: "version"}},
		},
	}
	summary := BuildAdmissionSummary(draft, catalog.DraftSkill{Available: true}, []AdmissionAttachmentFact{{ID: "asset", Name: "原图", State: "ready", VersionID: version}}, []AdmissionMentionFact{{InputMention: draft.Content.Mentions[0], Name: "咖啡", Available: true}})
	if !summary.InputReady || len(summary.Issues) != 0 || len(summary.Attachments) != 1 || len(summary.Mentions) != 1 {
		t.Fatalf("ready facts were rejected: %+v", summary)
	}
}

func TestBuildAdmissionSummaryRejectsUnavailableFactsWithoutPermissionLogic(t *testing.T) {
	draft := InputDraft{
		InputDraftMetadata: InputDraftMetadata{ID: "draft", Revision: "1", SchemaVersion: 1},
		Content:            &InputContent{Prompt: "营销视频", Attachments: []InputAttachment{{ID: "asset"}}},
	}
	summary := BuildAdmissionSummary(draft, catalog.DraftSkill{Available: false}, []AdmissionAttachmentFact{{ID: "asset", State: "unavailable"}}, nil)
	if summary.InputReady || len(summary.Issues) != 2 {
		t.Fatalf("unavailable facts were accepted: %+v", summary)
	}
	if summary.Issues[0].Code != "skill_unavailable" || summary.Issues[1].Code != "attachment_not_ready" {
		t.Fatalf("unexpected issue order: %+v", summary.Issues)
	}
}

func TestAdmissionSummaryRejectsMissingReferenceFacts(t *testing.T) {
	draft := InputDraft{InputDraftMetadata: InputDraftMetadata{ID: "draft", Revision: "1", SchemaVersion: 1}, Content: &InputContent{Prompt: "营销", Attachments: []InputAttachment{{ID: "attachment"}}, Mentions: []InputMention{{Kind: "product", ID: "product", VersionID: "version"}}}}
	out := BuildAdmissionSummary(draft, catalog.DraftSkill{Available: true}, nil, nil)
	if out.InputReady || len(out.Issues) != 2 {
		t.Fatalf("missing facts accepted: %+v", out)
	}
}
