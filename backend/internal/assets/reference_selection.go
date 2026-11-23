package assets

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"time"
)

// Selection checks are advisory reads of exact references, never project adoption.
type ReferenceSelectionInput struct{ Kind, ID, VersionID, Purpose, Region string }
type ReferenceSelectionCheck struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	VersionID string `json:"versionId"`
	Purpose   string `json:"purpose"`
	Region    string `json:"region"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

func (s *Service) CheckReferenceSelection(ctx context.Context, session identity.Session, wid string, in ReferenceSelectionInput) (ReferenceSelectionCheck, error) {
	var out ReferenceSelectionCheck
	if !objectKey.MatchString(in.ID) || !objectKey.MatchString(in.VersionID) || !licenseRegion.MatchString(in.Region) {
		return out, identity.ErrInvalid
	}
	if in.Kind != "file" && in.Kind != "product" && in.Kind != "store" && in.Kind != "brand" && in.Kind != "character" {
		return out, identity.ErrInvalid
	}
	if in.Purpose != "facts" && in.Purpose != "first_frame" && in.Purpose != "composition_audio" && in.Purpose != "visual_reference" {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = checkReferenceSelection(ctx, tx, wid, in, s.now())
		return err
	})
	return out, err
}
func checkReferenceSelection(ctx context.Context, tx Store, wid string, in ReferenceSelectionInput, at time.Time) (ReferenceSelectionCheck, error) {
	out := ReferenceSelectionCheck{Kind: in.Kind, ID: in.ID, VersionID: in.VersionID, Purpose: in.Purpose, Region: in.Region}
	unavailable := func(reason string) (ReferenceSelectionCheck, error) { out.Reason = reason; return out, nil }
	ref := StoryboardReference{Kind: in.Kind, ID: in.ID, VersionID: in.VersionID}
	switch in.Kind {
	case "file":
		row, err := tx.LockUpload(ctx, "", wid, in.ID)
		if errors.Is(err, identity.ErrNotFound) {
			return unavailable("该精确素材已不可访问，请显式另选。")
		}
		if err != nil {
			return out, err
		}
		if row.VersionID != in.VersionID || row.WorkspaceID != wid {
			return unavailable("该精确版本已不可用，不会替换为最新版本。")
		}
		out.Name = row.Name
		if row.State != "ready" || row.Media == nil {
			return unavailable("素材尚未技术就绪，请查看上传或验证进度。")
		}
		switch in.Purpose {
		case "first_frame":
			if row.Media.Kind != "image" {
				return unavailable("视频首帧只接受一张已就绪图片。")
			}
		case "composition_audio":
			if row.Media.Kind != "audio" {
				return unavailable("合成音轨只接受已就绪音频。")
			}
		default:
			return unavailable("当前图片生成方式不支持附件视觉参考；请在分镜中明确选择单首帧或合成音轨用途。")
		}
		ref.ID = in.VersionID
	case "product", "store", "brand":
		profile, err := tx.LoadProfile(ctx, wid, in.ID)
		if errors.Is(err, identity.ErrNotFound) {
			return unavailable("该资料已不可访问，请显式另选。")
		}
		if err != nil {
			return out, err
		}
		if profile.Kind != in.Kind {
			return out, identity.ErrNotFound
		}
		version, err := tx.LoadProfileVersion(ctx, wid, in.ID, in.VersionID)
		if errors.Is(err, identity.ErrNotFound) {
			return unavailable("该精确资料版本已不可用，不会替换为最新版本。")
		}
		if err != nil {
			return out, err
		}
		var data struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(version.Data, &data) != nil || version.SchemaVersion != 2 {
			return unavailable("历史资料须先核对为可用字段及文件版本。")
		}
		out.Name = data.Name
		if in.Purpose != "facts" {
			return unavailable("资料仅用于已核对文字事实；当前不支持将资料图片作为视觉参考。")
		}
	case "character":
		reader, ok := tx.(StoryboardCharacterStore)
		if !ok {
			return out, ErrUnavailable
		}
		_, _, err := reader.StoryboardCharacterFiles(ctx, wid, in.ID, in.VersionID)
		if errors.Is(err, identity.ErrNotFound) {
			return unavailable("该精确角色版本已不可访问。")
		}
		if err != nil {
			return out, err
		}
		if in.Purpose != "facts" {
			return unavailable("角色选用不表示模型已读取形象图片；当前不支持角色视觉参考。")
		}
	default:
		return out, identity.ErrInvalid
	}
	if err := RequireReferenceLicenses(ctx, tx, wid, in.Region, []StoryboardReference{ref}, at); err != nil {
		var blocked *LicenseBlockedError
		if errors.As(err, &blocked) {
			return unavailable("当前用途或地域的许可未通过，可能缺失、过期或已撤销；请先维护许可。")
		}
		if errors.Is(err, identity.ErrNotFound) {
			return unavailable("该精确引用已不可访问，请显式另选。")
		}
		return out, err
	}
	out.Available = true
	return out, nil
}
