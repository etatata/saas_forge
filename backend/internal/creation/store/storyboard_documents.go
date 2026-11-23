package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"strconv"
)

func (s *Store) ReadDocument(ctx context.Context, wid, project string, lock bool) (creation.StoryboardDocument, error) {
	var out creation.StoryboardDocument
	var raw []byte
	q := `SELECT document FROM creation_storyboard_documents WHERE workspace_id=$1 AND project_id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	e := s.tx.QueryRowContext(ctx, q, wid, project).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e
}
func (s *Store) WriteDocument(ctx context.Context, wid, project, actor string, d creation.StoryboardDocument, expected int64) error {
	raw, e := json.Marshal(d)
	if e != nil {
		return e
	}
	if expected == 0 {
		result, e := s.tx.ExecContext(ctx, `INSERT INTO creation_storyboard_documents(id,workspace_id,project_id,revision,document,updated_by) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, d.ID, wid, project, d.Revision, raw, actor)
		return requireOne(result, e)
	}
	result, e := s.tx.ExecContext(ctx, `UPDATE creation_storyboard_documents SET revision=$1,document=$2,updated_by=$3 WHERE workspace_id=$4 AND project_id=$5 AND id=$6 AND revision=$7`, d.Revision, raw, actor, wid, project, d.ID, expected)
	return requireOne(result, e)
}
func (s *Store) InsertDocumentVersion(ctx context.Context, wid, project string, d creation.StoryboardDocument) error {
	raw, e := json.Marshal(d)
	if e != nil {
		return e
	}
	result, e := s.tx.ExecContext(ctx, `INSERT INTO creation_storyboard_versions(workspace_id,project_id,document_id,revision,document) VALUES($1,$2,$3,$4,$5) ON CONFLICT(workspace_id,project_id,revision) DO UPDATE SET document=EXCLUDED.document WHERE creation_storyboard_versions.document->>'confirmed'='false' AND EXCLUDED.document->>'confirmed'='true'`, wid, project, d.ID, d.Revision, raw)
	return requireOne(result, e)
}
func (s *Store) ReadDocumentVersion(ctx context.Context, wid, project, revision string) (creation.StoryboardDocument, error) {
	var out creation.StoryboardDocument
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM creation_storyboard_versions WHERE workspace_id=$1 AND project_id=$2 AND revision=$3`, wid, project, revision).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e
}
func (s *Store) CheckDocumentReferences(ctx context.Context, session identity.Session, wid, project string, c creation.StoryboardContent, confirm bool) error {
	if err := s.CheckDocumentReferenceFacts(ctx, wid, c); err != nil {
		return err
	}
	if err := s.checkNarrationSources(ctx, wid, project, c); err != nil {
		return err
	}
	if s.refs.DocumentDependencies != nil {
		return s.refs.DocumentDependencies(ctx, session, wid, project, c, confirm)
	}
	if len(c.Characters) > 0 || len(c.AudioTracks) > 0 {
		return creation.ErrUnavailable
	}
	for _, shot := range c.Shots {
		if shot.KeyframeVersionID != nil {
			return creation.ErrUnavailable
		}
	}
	return nil
}

var _ creation.DocumentStore = (*Store)(nil)

// CheckDocumentReferenceFacts reads only exact ready metadata. It does not
// register or replace a project's current automatic license source.
func (s *Store) CheckDocumentReferenceFacts(ctx context.Context, wid string, c creation.StoryboardContent) error {
	if c.SchemaVersion == 2 {
		if c.ProductionProfile == nil {
			return identity.ErrInvalid
		}
		skill, err := s.ReadSkill(ctx, c.ProductionProfile.SkillVersionID)
		if err != nil {
			return err
		}
		if err := creation.ValidateStoryboardProfileReference(*c.ProductionProfile, skill); err != nil {
			return err
		}
	}
	for _, r := range c.Characters {
		_, ready, e := s.ReadMention(ctx, wid, creation.InputMention{Kind: "character", ID: r.ID, VersionID: r.VersionID})
		if e != nil {
			return e
		}
		if !ready {
			return identity.ErrNotFound
		}
	}
	files := filevaultstore.New(s.tx)
	for _, shot := range c.Shots {
		if shot.KeyframeVersionID != nil {
			if e := files.RequireStoryboardFile(ctx, wid, *shot.KeyframeVersionID, "image", 0); e != nil {
				return e
			}
		}
	}
	for _, track := range c.AudioTracks {
		start, _ := strconv.ParseInt(track.StartMs, 10, 64)
		end, _ := strconv.ParseInt(track.EndMs, 10, 64)
		offset, _ := strconv.ParseInt(track.OffsetMs, 10, 64)
		if c.SchemaVersion == 2 {
			if e := files.RequireStoryboardAudio(ctx, wid, track.FileVersionID, track.FileSHA256, offset+end-start); e != nil {
				return e
			}
		} else if e := files.RequireStoryboardFile(ctx, wid, track.FileVersionID, "audio", offset+end-start); e != nil {
			return e
		}
	}
	return nil
}

func (s *Store) CheckDocumentAlignmentSources(ctx context.Context, session identity.Session, wid, project string, c creation.StoryboardContent) error {
	if err := s.CheckDocumentReferenceFacts(ctx, wid, c); err != nil {
		return err
	}
	if err := s.checkNarrationSources(ctx, wid, project, c); err != nil {
		return err
	}
	if s.refs.DocumentAccess == nil {
		return creation.ErrUnavailable
	}
	return s.refs.DocumentAccess(ctx, session, wid, project, c)
}

func (s *Store) checkNarrationSources(ctx context.Context, wid, project string, c creation.StoryboardContent) error {
	for _, fact := range c.CaptionAlignments {
		base, err := s.ReadDocumentVersion(ctx, wid, project, fact.SourceRevision)
		if err != nil {
			return err
		}
		if err = creation.VerifyNarrationAlignmentSource(base, c, fact); err != nil {
			return err
		}
	}
	return nil
}
