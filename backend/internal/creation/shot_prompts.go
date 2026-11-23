package creation

import (
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

func CompileScriptPrompt(rule, request string, template StoryboardContent, profiles ...*ProductionProfileSource) (string, error) {
	if !ShotRuleAvailable(rule) {
		return "", ErrShotRuleUnavailable
	}
	if len(profiles) > 1 {
		return "", kernel.ErrInvalid
	}
	var profile *ProductionProfileSource
	if len(profiles) == 1 {
		profile = profiles[0]
	}
	if _, err := CompileProductionProfile(rule, profile); err != nil {
		return "", err
	}
	if !utf8.ValidString(request) || strings.TrimSpace(request) == "" || containsInputControl(request) {
		return "", kernel.ErrInvalid
	}
	if _, e := ValidateStoryboardContent(template); e != nil {
		return "", e
	}
	raw, _ := json.Marshal(template)
	prompt := "请为以下商品需求生成中文营销分镜。只输出JSON对象，不要Markdown。严格沿用模板字段、类型、镜头数量、ID、时段、地域、比例及分辨率，可修改script/title/dialogue。script写已提供的商品与场景事实摘要；title写视觉画面描述；dialogue仅作为字幕台词，不得把字幕代替商品描述。不要新增素材、人物、文件或音轨引用。需求：" + request + "\nJSON模板：" + string(raw)
	if len(prompt) > 65536 {
		return "", kernel.ErrInvalid
	}
	return prompt, nil
}

// V1 is supplier independent. Body text/ordinary names are never globally
// replaced, and dialogue is kept solely in the original source for captions.
func shotPromptsV1(document StoryboardContent, shot StoryboardShot) (string, string) {
	visual := "商品与场景事实：" + document.Script + "。商业静物关键帧：" + shot.Title + "。画面比例：" + document.AspectRatio + "。保持商品事实，无新增文字、人物或商标。不要在画面绘制字幕或对白。"
	motion := "商品与场景事实：" + document.Script + "。以首帧商品为准，缓慢平稳推进镜头，保持商品形状、材质和构图连续。镜头场景：" + shot.Title + "。不要新增人物、文字、字幕或商标，不生成语音。"
	return visual, motion
}
