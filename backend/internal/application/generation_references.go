package application

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	assetfacts "dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/assets/readmodel/mentions"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type generationReferenceAssets interface {
	LoadProfileVersion(context.Context, string, string, string) (assetfacts.ProfileVersion, error)
	assets.StoryboardCharacterStore
}
type generationReferenceReader struct {
	generationReferenceAssets
	assetfacts.DraftMentionStore
}

func (g *m1Generator) referencePlan(ctx context.Context, tx *sql.Tx, s m1GenerationScope, constraints catalog.ExecutionConstraintSnapshot, rule string) (creation.ReferencePlan, error) {
	var out creation.ReferencePlan
	if s.input.Request.LicenseRegion == nil {
		return out, creation.ErrRequestRegionRequired
	}
	region := *s.input.Request.LicenseRegion
	stage := map[string]string{"script.generate": "script", "image.generate": "keyframe", "video.image_to_video": "video"}[s.line.CapabilityCode]
	sources := []creation.ReferenceSource{}
	reader := generationReferenceReader{assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), mentions.New(tx)}
	addFile := func(kind, id, version, revision, role, file string) error {
		fact, e := filevaultstore.ReadyVersion(ctx, tx, s.input.Job.WorkspaceID, file)
		if e != nil {
			return e
		}
		if fact.WorkspaceID != s.input.Job.WorkspaceID || role == "first_frame" && (fact.Kind != "image" || fact.ByteSize > 20<<20) {
			return kernel.ErrInvalid
		}
		sources = append(sources, creation.ReferenceSource{Kind: kind, ID: id, VersionID: version, Revision: revision, FileVersionID: fact.VersionID, Digest: fact.SHA256, MediaKind: fact.Kind, Role: role, Purpose: "marketing", Region: region})
		return nil
	}
	entity := func(kind, id, version string) error {
		fact, e := assets.ResolveGenerationReference(ctx, reader, s.input.Job.WorkspaceID, kind, id, version)
		if e != nil {
			return e
		}
		sources = append(sources, creation.ReferenceSource{Kind: kind, ID: id, VersionID: version, Revision: fact.Revision, Name: fact.Name, Text: fact.Text, Role: "facts", Purpose: "marketing", Region: region})
		for _, file := range fact.Files {
			if e = addFile(kind, id, version, fact.Revision, file.Role, file.FileVersionID); e != nil {
				return e
			}
		}
		return nil
	}
	for _, m := range s.input.Request.Mentions {
		if e := entity(m.Kind, m.ID, m.VersionID); e != nil {
			return out, e
		}
	}
	for _, c := range s.document.Characters {
		if e := entity("character", c.ID, c.VersionID); e != nil {
			return out, e
		}
	}
	for _, a := range s.input.Request.Attachments {
		if a.FileVersionID == nil {
			return out, creation.ErrReferenceAmbiguous
		}
		fact, e := filevaultstore.ReadyVersion(ctx, tx, s.input.Job.WorkspaceID, *a.FileVersionID)
		if e != nil {
			return out, e
		}
		if e = addFile("file", fact.FileID, fact.VersionID, "", "attachment", fact.VersionID); e != nil {
			return out, e
		}
	}
	if stage == "video" {
		if s.validationFrame != nil {
			f := s.validationFrame
			sources = append(sources, creation.ReferenceSource{Kind: "validation_artifact", ID: f.AttemptID, VersionID: f.AttemptID, Digest: f.SHA256, MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: region})
		} else {
			if s.shot.KeyframeVersionID == nil {
				return out, creation.ErrReferenceAmbiguous
			}
			f, e := filevaultstore.ReadyVersion(ctx, tx, s.input.Job.WorkspaceID, *s.shot.KeyframeVersionID)
			if e != nil {
				return out, e
			}
			if e = addFile("file", f.FileID, f.VersionID, "", "first_frame", f.VersionID); e != nil {
				return out, e
			}
		}
	}
	digest := m1Digest(s.input.Request)
	revision := s.budget.SourceRevision
	if stage != "script" {
		var e error
		digest, e = creation.ValidateStoryboardContent(s.document)
		if e != nil {
			return out, e
		}
	}
	if s.input.Command.Storyboard != nil {
		doc, e := m1FrozenDocument(s.input.Command.Storyboard)
		if e != nil {
			return out, e
		}
		revision = doc.ProjectRevision
	}
	return creation.CompileReferences(creation.ReferenceScope{RuleVersion: rule, WorkspaceID: s.input.Job.WorkspaceID, ProjectID: s.input.Command.ProjectID, RequestID: s.input.Job.RequestID, ProjectRevision: revision, DocumentDigest: digest, CompilationRule: s.compilationRule, CompilationDigest: s.compilationDigest, ConstraintDigest: constraints.Digest, ExecutionDigest: m1Digest(constraints.Selection), Region: region, Stage: stage, ShotID: s.shot.ID}, sources)
}
func (g *m1Generator) bindGenerationReferences(ctx context.Context, tx *sql.Tx, s *m1GenerationScope, constraints catalog.ExecutionConstraintSnapshot, existing bool) error {
	rule := creation.ReferenceCompilerV1
	if !existing && s.repair != nil {
		if !creation.ShotRuleAvailable(s.repair.authority.CompilerRule) {
			return ai.ErrRequestConstraints
		}
	} else if !existing && s.line.CapabilityCode != "script.generate" {
		job := s.input.Job.JobID
		if s.previewScriptJob != "" {
			job = s.previewScriptJob
		} else if s.validationSource == "" {
			var e error
			job, e = workflowstore.New(tx).StartJob(ctx, s.input.Job.WorkspaceID, s.compilerRunID())
			if e != nil {
				return e
			}
		}
		original, found, e := aistore.New(tx).FindAttempt(ctx, s.input.Job.WorkspaceID, job, 1)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		rule = original.Metadata.ReferenceRule
		if !creation.ReferenceRuleAvailable(rule) {
			return ai.ErrRequestConstraints
		}
	}
	if existing {
		rule = s.attempt.Metadata.ReferenceRule
		if !creation.ReferenceRuleAvailable(rule) {
			return ai.ErrRequestConstraints
		}
	}
	plan, e := g.referencePlan(ctx, tx, *s, constraints, rule)
	if e != nil {
		return e
	}
	bindings := make([]ai.ReferenceBinding, 0, len(plan.Sources))
	for n, src := range plan.Sources {
		digest := src.Digest
		if src.Role == "facts" {
			digest = m1Digest(src)
		}
		bindings = append(bindings, ai.ReferenceBinding{Position: n, Kind: src.Kind, EntityID: src.ID, VersionID: src.VersionID, FileVersionID: src.FileVersionID, MediaKind: src.MediaKind, Role: src.Role, Purpose: src.Purpose, Region: src.Region, Digest: digest})
	}
	policy := ai.ReferencePolicy{Rule: plan.RuleVersion, ScopeDigest: plan.Digest, Bindings: bindings}
	text, e := ai.CanonicalReferenceBindings(bindings)
	if e != nil {
		return e
	}
	digest := ai.ReferencePolicyDigest(policy)
	if existing && (s.attempt.Metadata.ReferenceDigest != digest || s.attempt.Metadata.ReferenceScopeDigest != plan.Digest || s.attempt.Metadata.ReferenceBindings != text) {
		return kernel.ErrConflict
	}
	if s.line.CapabilityCode == "script.generate" {
		s.scriptPrompt, e = creation.AppendReferenceFacts(s.scriptPrompt, plan)
	} else {
		if s.compiled == nil {
			return kernel.ErrConflict
		}
		shot := *s.compiled
		shot.VisualPrompt, e = creation.AppendReferenceFacts(shot.VisualPrompt, plan)
		if e == nil {
			shot.MotionPrompt, e = creation.AppendReferenceFacts(shot.MotionPrompt, plan)
		}
		s.compiled = &shot
	}
	if e != nil {
		return e
	}
	s.references = &policy
	if !existing {
		s.attempt.Metadata.ReferenceRule = rule
		s.attempt.Metadata.ReferenceScopeDigest = plan.Digest
		s.attempt.Metadata.ReferenceDigest = digest
		s.attempt.Metadata.ReferenceBindings = text
	}
	return nil
}
func m1FrameMedia(s m1GenerationScope, raw []byte) ([]ai.MediaInput, error) {
	if s.references == nil {
		return nil, ai.ErrRequestConstraints
	}
	for _, b := range s.references.Bindings {
		if b.Role == "first_frame" {
			if ai.RequestPromptDigest(string(raw)) != b.Digest {
				return nil, kernel.ErrConflict
			}
			contentType := http.DetectContentType(raw)
			if contentType != "image/png" && contentType != "image/jpeg" {
				return nil, creation.ErrReferenceUnsupported
			}
			return []ai.MediaInput{{Kind: "image", Role: "first_frame", URL: "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(raw), SourceVersionID: b.VersionID, ContentDigest: b.Digest}}, nil
		}
	}
	return nil, ai.ErrRequestConstraints
}
