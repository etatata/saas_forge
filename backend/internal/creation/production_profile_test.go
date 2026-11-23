package creation

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

const profileSkillVersion = "11111111-1111-4111-8111-111111111111"

func profileInput(t *testing.T, fields map[string]any) InputContent {
	t.Helper()
	fields["prompt"] = "营销"
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var input InputContent
	if err = json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	return input
}

func profileSkill() catalog.DraftSkill {
	version := profileSkillVersion
	return catalog.DraftSkill{SkillID: "22222222-2222-4222-8222-222222222222", VersionID: &version, Available: true, Workflow: "marketing_video", ProductionProfiles: []catalog.ProductionProfile{catalog.StaticProductProfile()}}
}

func TestProductionProfileSummaryResolvesExactServerSource(t *testing.T) {
	for _, key := range []any{nil, "product-still"} {
		fields := map[string]any{"skillVersionId": profileSkillVersion}
		if key != nil {
			fields["productionProfileKey"] = key
		}
		input := profileInput(t, fields)
		out := BuildAdmissionSummary(InputDraft{InputDraftMetadata: InputDraftMetadata{ID: "draft", Revision: "1", SchemaVersion: 1}, Content: &input}, profileSkill(), nil, nil)
		raw, _ := json.Marshal(out)
		var summary struct {
			Source *struct {
				Version string                    `json:"skillVersionId"`
				Digest  string                    `json:"digest"`
				Rule    string                    `json:"compilerRule"`
				Profile catalog.ProductionProfile `json:"profile"`
			} `json:"productionProfile"`
		}
		if err := json.Unmarshal(raw, &summary); err != nil {
			t.Fatal(err)
		}
		digest, err := catalog.ProductionProfileDigest(catalog.StaticProductProfile())
		if err != nil {
			t.Fatal(err)
		}
		if !out.InputReady || summary.Source == nil || summary.Source.Version != profileSkillVersion || summary.Source.Digest != digest || summary.Source.Rule != "marketing-profile-v1" || summary.Source.Profile != catalog.StaticProductProfile() {
			t.Fatalf("exact profile source missing: %s", raw)
		}
	}
}

func TestProductionProfileSummaryRejectsUnsupportedOrCrossVersionSelection(t *testing.T) {
	for _, tc := range []struct {
		version string
		key     string
		legacy  bool
	}{{profileSkillVersion, "unknown", false}, {"33333333-3333-4333-8333-333333333333", "product-still", false}, {profileSkillVersion, "product-still", true}} {
		input := profileInput(t, map[string]any{"skillVersionId": tc.version, "productionProfileKey": tc.key})
		skill := profileSkill()
		if tc.legacy {
			skill.ProductionProfiles = nil
		}
		out := BuildAdmissionSummary(InputDraft{InputDraftMetadata: InputDraftMetadata{ID: "draft", Revision: "1", SchemaVersion: 1}, Content: &input}, skill, nil, nil)
		if out.InputReady || len(out.Issues) == 0 {
			t.Fatalf("invalid profile became executable: %+v", tc)
		}
	}
}

func TestProductionProfileDraftRetainsOnlyReferenceAndRejectsClientRules(t *testing.T) {
	s, _ := memoryInputService(t)
	ctx := context.Background()
	session := identity.Session{UserID: "actor", IdentityDomain: identity.Merchant}
	input := profileInput(t, map[string]any{"skillVersionId": profileSkillVersion, "productionProfileKey": "product-still"})
	out, err := s.SaveInput(ctx, session, "space", "profile-draft", InputWrite{ExpectedRevision: "0", Mode: "guided", Content: input})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out.Content)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if string(fields["productionProfileKey"]) != `"product-still"` || fields["productionProfile"] != nil {
		t.Fatalf("draft did not retain only profile reference: %s", raw)
	}
}

func TestProductionProfileDraftRejectsClientSourceDeclaration(t *testing.T) {
	s, _ := memoryInputService(t)
	ctx := context.Background()
	session := identity.Session{UserID: "actor", IdentityDomain: identity.Merchant}
	bad := profileInput(t, map[string]any{"productionProfile": map[string]any{"skillVersionId": profileSkillVersion, "digest": "client-digest", "compilerRule": "client-rule", "profile": catalog.StaticProductProfile()}})
	_, err := s.SaveInput(ctx, session, "space", "forged-profile", InputWrite{ExpectedRevision: "0", Mode: "guided", Content: bad})
	if !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("client profile declaration was saved", err)
	}
}

type profileExecutionStore struct{ source ExecutionRequestSource }

func (s profileExecutionStore) ReadExecutionRequest(context.Context, RequestExecutionIdentity) (ExecutionRequestSource, bool, error) {
	return s.source, true, nil
}

func TestProductionProfileExecutionSourceRejectsFrozenIdentityOrDeclarationDrift(t *testing.T) {
	s, _ := memoryInputService(t)
	id := RequestExecutionIdentity{WorkspaceID: "44444444-4444-4444-8444-444444444444", ProjectID: "55555555-5555-4555-8555-555555555555", TaskID: "66666666-6666-4666-8666-666666666666", RequestID: "77777777-7777-4777-8777-777777777777", WorkflowType: "marketing_video"}
	actor := "88888888-8888-4888-8888-888888888888"
	for _, name := range []string{"valid", "digest", "version", "rule", "key", "missing source", "metadata version", "legacy"} {
		t.Run(name, func(t *testing.T) {
			key, version := "product-still", profileSkillVersion
			digest, err := catalog.ProductionProfileDigest(catalog.StaticProductProfile())
			if err != nil {
				t.Fatal(err)
			}
			input := InputContent{Prompt: "营销", SkillVersionID: &version, ProductionProfileKey: &key, ProductionProfile: &ProductionProfileSource{SkillVersionID: version, Digest: digest, CompilerRule: ProductionProfileCompilerV1, Profile: catalog.StaticProductProfile()}}
			actualVersion := version
			switch name {
			case "digest":
				input.ProductionProfile.Digest = "wrong"
			case "version":
				input.ProductionProfile.SkillVersionID = id.ProjectID
			case "rule":
				input.ProductionProfile.CompilerRule = "future-rule"
			case "key":
				key = "unknown"
			case "missing source":
				input.ProductionProfile = nil
			case "metadata version":
				actualVersion = id.ProjectID
			case "legacy":
				input.ProductionProfile = nil
				input.ProductionProfileKey = nil
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			body, err := s.sealInput(id.WorkspaceID, actor, "request:"+id.RequestID, "1", raw)
			if err != nil {
				t.Fatal(err)
			}
			store := profileExecutionStore{ExecutionRequestSource{Identity: id, ActorID: actor, SkillVersionID: actualVersion, FrozenRequestInput: FrozenRequestInput{Revision: "1", Ciphertext: body}}}
			_, err = s.ExecutionRequestInputTx(context.Background(), store, id)
			if name == "valid" || name == "legacy" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, ErrUnavailable) {
				t.Fatal("frozen profile drift admitted", err)
			}
		})
	}
}
