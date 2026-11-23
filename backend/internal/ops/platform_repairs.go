package ops

import (
	"context"
	"reflect"
	"time"

	"dianying.local/backend/internal/kernel"
)

const M1ProductRepairPolicy = "m1-product-repair-v1"

type PlatformRepairInput struct {
	WorkspaceID         string `json:"workspaceId"`
	SourceWorkVersionID string `json:"sourceWorkVersionId"`
	QualityEventID      string `json:"qualityEventId"`
	BusinessRef         string `json:"businessRef"`
}
type PlatformRepairStage struct {
	CapabilityCode   string `json:"capabilityCode"`
	SourceOutputID   string `json:"sourceOutputId"`
	OriginalActionID string `json:"originalActionId"`
	UnitID           string `json:"unitId"`
	LineKey          string `json:"lineKey"`
	LogicalUnitID    string `json:"logicalUnitId"`
	RepairScopeID    string `json:"repairScopeId"`
	Quantity         string `json:"quantity"`
	OutputDigest     string `json:"outputDigest"`
}
type PlatformRepairSource struct {
	ProjectID      string                `json:"projectId"`
	TaskID         string                `json:"taskId"`
	RequestID      string                `json:"requestId"`
	CreatorID      string                `json:"creatorId"`
	FileID         string                `json:"fileId"`
	FileVersionID  string                `json:"fileVersionId"`
	FileSHA256     string                `json:"fileSHA256"`
	DocumentDigest string                `json:"documentDigest"`
	QualityPolicy  string                `json:"qualityPolicy"`
	ScopeDigest    string                `json:"scopeDigest"`
	Stages         []PlatformRepairStage `json:"stages"`
}
type PlatformRepairRequest struct {
	ID        string               `json:"id"`
	ActorID   string               `json:"actorId"`
	Policy    string               `json:"policy"`
	Input     PlatformRepairInput  `json:"input"`
	Source    PlatformRepairSource `json:"source"`
	CreatedAt time.Time            `json:"createdAt"`
}
type PlatformRepairStageEffect struct {
	PlatformRepairStage
	ActionID string `json:"actionId"`
}
type PlatformRepairEffect struct {
	TaskID      string                      `json:"taskId"`
	RequestID   string                      `json:"requestId"`
	InputDigest string                      `json:"inputDigest"`
	Stages      []PlatformRepairStageEffect `json:"stages"`
}
type PlatformRepairReceipt struct {
	ID         string                `json:"id"`
	Request    PlatformRepairRequest `json:"request"`
	Effect     PlatformRepairEffect  `json:"effect"`
	RecordedAt time.Time             `json:"recordedAt"`
}
type PlatformRepairStore interface {
	DBNow(context.Context) (time.Time, error)
	LockPlatformRepairBusiness(context.Context, string, string) error
	FindPlatformRepair(context.Context, string, string) (PlatformRepairReceipt, bool, error)
	InsertPlatformRepairRequest(context.Context, PlatformRepairRequest) error
	InsertPlatformRepairReceipt(context.Context, PlatformRepairReceipt) error
}
type PlatformRepairSourceVerifier func(context.Context) (PlatformRepairSource, error)
type PlatformRepairPreparer func(context.Context, PlatformRepairRequest) (PlatformRepairEffect, error)

func PreparePlatformRepairTx(ctx context.Context, s PlatformRepairStore, actor string, in PlatformRepairInput, verify PlatformRepairSourceVerifier, prepare PlatformRepairPreparer) (PlatformRepairReceipt, error) {
	var empty PlatformRepairReceipt
	if s == nil || verify == nil || prepare == nil {
		return empty, ErrUnavailable
	}
	if !creditID.MatchString(actor) || !creditID.MatchString(in.WorkspaceID) || !creditID.MatchString(in.SourceWorkVersionID) || !creditID.MatchString(in.QualityEventID) || !creditReference.MatchString(in.BusinessRef) {
		return empty, kernel.ErrInvalid
	}
	if e := s.LockPlatformRepairBusiness(ctx, in.WorkspaceID, in.BusinessRef); e != nil {
		return empty, e
	}
	if old, found, e := s.FindPlatformRepair(ctx, in.WorkspaceID, in.BusinessRef); e != nil {
		return empty, e
	} else if found {
		if old.Request.Input != in {
			return empty, kernel.ErrConflict
		}
		source, e := verify(ctx)
		if e != nil {
			return empty, e
		}
		if !reflect.DeepEqual(source, old.Request.Source) {
			return empty, kernel.ErrConflict
		}
		return old, nil
	}
	source, e := verify(ctx)
	if e != nil {
		return empty, e
	}
	if !validPlatformRepairSource(source) {
		return empty, kernel.ErrConflict
	}
	at, e := s.DBNow(ctx)
	if e != nil {
		return empty, e
	}
	request := PlatformRepairRequest{ID: kernel.NewID(), ActorID: actor, Input: in, Source: source, Policy: M1ProductRepairPolicy, CreatedAt: at}
	if e = s.InsertPlatformRepairRequest(ctx, request); e != nil {
		return empty, e
	}
	effect, e := prepare(ctx, request)
	if e != nil {
		return empty, e
	}
	if !creditID.MatchString(effect.TaskID) || effect.TaskID == source.TaskID || !creditID.MatchString(effect.RequestID) || effect.RequestID == source.RequestID || !repairDigest(effect.InputDigest) || len(effect.Stages) != len(source.Stages) {
		return empty, kernel.ErrConflict
	}
	for n, stage := range effect.Stages {
		if !reflect.DeepEqual(stage.PlatformRepairStage, source.Stages[n]) || !creditID.MatchString(stage.ActionID) {
			return empty, kernel.ErrConflict
		}
	}
	at, e = s.DBNow(ctx)
	if e != nil {
		return empty, e
	}
	receipt := PlatformRepairReceipt{ID: kernel.NewID(), Request: request, Effect: effect, RecordedAt: at}
	return receipt, s.InsertPlatformRepairReceipt(ctx, receipt)
}
func repairDigest(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, c := range v {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func validPlatformRepairSource(s PlatformRepairSource) bool {
	for _, id := range []string{s.ProjectID, s.TaskID, s.RequestID, s.CreatorID, s.FileID, s.FileVersionID} {
		if !creditID.MatchString(id) {
			return false
		}
	}
	if !repairDigest(s.FileSHA256) || !repairDigest(s.DocumentDigest) || !repairDigest(s.ScopeDigest) || s.QualityPolicy == "" || len(s.Stages) != 2 {
		return false
	}
	for n, stage := range s.Stages {
		if stage.CapabilityCode != []string{"image.generate", "video.image_to_video"}[n] || !repairDigest(stage.OutputDigest) || stage.LineKey == "" || stage.Quantity == "" {
			return false
		}
		for _, id := range []string{stage.SourceOutputID, stage.OriginalActionID, stage.UnitID, stage.LogicalUnitID, stage.RepairScopeID} {
			if !creditID.MatchString(id) {
				return false
			}
		}
	}
	return true
}
