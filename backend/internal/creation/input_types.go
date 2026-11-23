package creation

import (
	"context"
	"crypto/cipher"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

type InputAttachment struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	UploadID      *string `json:"uploadId"`
	FileVersionID *string `json:"fileVersionId"`
}
type InputMention struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	VersionID string `json:"versionId"`
}
type InputContent struct {
	SamplePolicy         string                   `json:"samplePolicy,omitempty"`
	ProductionProfileKey *string                  `json:"productionProfileKey,omitempty"`
	ProductionProfile    *ProductionProfileSource `json:"productionProfile,omitempty"`
	// LicenseRegion is added only to the frozen request by the sending decision.
	LicenseRegion  *string                    `json:"licenseRegion,omitempty"`
	Prompt         string                     `json:"prompt"`
	SkillVersionID *string                    `json:"skillVersionId"`
	Attachments    []InputAttachment          `json:"attachments"`
	Mentions       []InputMention             `json:"mentions"`
	Preferences    map[string]json.RawMessage `json:"preferences"`
}
type InputWrite struct {
	ExpectedRevision string       `json:"expectedRevision"`
	Mode             string       `json:"mode"`
	Content          InputContent `json:"content"`
}
type InputDraftMetadata struct {
	ID             string    `json:"id"`
	WorkspaceID    string    `json:"workspaceId"`
	IdentityDomain string    `json:"identityDomain"`
	Revision       string    `json:"revision"`
	Mode           string    `json:"mode"`
	SchemaVersion  int       `json:"schemaVersion"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
type InputDraft struct {
	InputDraftMetadata
	Content       *InputContent   `json:"content"`
	LegacyContent json.RawMessage `json:"legacyContent"`
}
type InputDraftPage struct {
	Items      []InputDraftMetadata `json:"items"`
	NextCursor *string              `json:"nextCursor"`
}

// InputPorts 只负责进入已授权事务；同事务的持久化事实由 InputStore 提供。
type InputPorts struct {
	Within func(context.Context, identity.Session, string, func(InputStore) error) error
}
type StoredInput struct {
	Metadata      InputDraftMetadata
	LegacyContent json.RawMessage
	Ciphertext    []byte
}
type InputPosition struct {
	UpdatedAt time.Time
	ID        string
}
type InputStore interface {
	ReadInput(context.Context, string, string, string, bool) (StoredInput, error)
	WriteInput(context.Context, string, string, string, string, int64, time.Time, []byte) error
	ListInputMetadata(context.Context, string, string, *InputPosition, int) ([]InputDraftMetadata, error)
	ReadSkill(context.Context, string) (catalog.DraftSkill, error)
	ReadSkills(context.Context) ([]catalog.DraftSkill, error)
	ReadAttachment(context.Context, string, string) (InputFileFact, error)
	ReadMention(context.Context, string, InputMention) (string, bool, error)
}
type InputFileFact struct{ VersionID, Name, State string }
type privateInputs struct {
	cipher cipher.AEAD
	ports  InputPorts
}
