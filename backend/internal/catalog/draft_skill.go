package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
)

// DraftSkill 是公共选择事实，不携带路由、凭证或价格。
type DraftSkill = facts.DraftSkill

func skillSelection(row facts.SkillVersion) DraftSkill {
	id := row.VersionID
	profiles, err := normalizeProfiles(row.ProductionProfiles)
	return DraftSkill{ProductionProfiles: profiles, SkillID: row.SkillID, Code: row.Code, Name: row.Name, VersionID: &id, Workflow: row.Workflow, Available: row.Workflow == "marketing_video" && err == nil}
}

// DraftSkillTx 在调用方授权事务中读取候选；空选择只使用真实已发布的默认技能。
func (s *Service) DraftSkillTx(ctx context.Context, store facts.SkillReader, version string) (DraftSkill, error) {
	var row facts.SkillVersion
	var found bool
	var err error
	if version == "" {
		row, found, err = store.ReadCurrentPublishedSkill(ctx, "marketing_video")
	} else {
		row, found, err = store.ReadPublishedSkillVersion(ctx, version)
	}
	if err != nil {
		return DraftSkill{}, err
	}
	if !found {
		out := DraftSkill{Defaulted: version == ""}
		if out.Defaulted {
			out.Code = "marketing_video"
			out.Name = "营销视频"
			out.Workflow = "marketing_video"
		}
		return out, nil
	}
	out := skillSelection(row)
	out.Defaulted = version == ""
	return out, enrichPreferenceSupport(ctx, store, &out)
}
func (s *Service) DraftSkillsTx(ctx context.Context, store facts.SkillReader) ([]DraftSkill, error) {
	rows, err := store.ListPublishedSkills(ctx)
	if err != nil {
		return nil, err
	}
	out := []DraftSkill{}
	for _, row := range rows {
		item := skillSelection(row)
		if err := enrichPreferenceSupport(ctx, store, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}
