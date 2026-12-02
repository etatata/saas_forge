# Proposal

## Why

当前博客和产品文档编辑器把语言放在路由中，页面只提供保存草稿、审核、批准和双语发布流程。SEO 数据虽然以 JSON 保存，后台只提交标题，公开页面也没有完整消费描述等字段，导致单语言内容发布和搜索结果优化都需要绕过页面能力。

## What Changes

- 增加博客和产品文档的显式语言字段，语言限定为 `zh-CN` 和 `en-US`。
- 保留并明确 slug 字段，按内容类型、语言和 slug 保存单一当前内容。
- 为博客和产品文档提供单语言直接发布，提交内容后在同一事务中保存并公开。
- **BREAKING** 移除博客和产品文档页面上的保存草稿、审核、批准、转为草稿和发布双语版本操作。
- 直接发布使用 `content.publish` 权限、现有 MFA 重新验证和发布审计。
- 下线博客和产品文档时使用归档状态，公开列表、详情、sitemap 和 `llms.txt` 排除归档内容。
- 增加 SEO 标题、描述、Open Graph 标题、Open Graph 描述和 Open Graph 图片字段，并为博客和文档页面接入相应 metadata。
- canonical、hreflang 和 robots 由系统根据公开状态生成，后台不提供任意覆盖入口。
- 保留历史 `review_status` 数据列用于兼容读取，不再把审核结果作为博客和文档直接发布条件。
- 落地页及其他未纳入本变更的内容类型继续使用现有状态流程。

## Capabilities

### New Capabilities

- `localized-content-publishing`: 博客和产品文档的单语言编辑、SEO metadata、直接发布、归档和公开索引行为。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范，相关行为在本变更中建立新的能力规范，并引用既有内容基线。

## Impact

- 修改后台博客和文档编辑器、语言选择、SEO 表单和直接发布交互。
- 修改 Admin API 内容发布请求、内容存储事务、归档语义和权限校验。
- 修改博客、文档详情页的 metadata、Open Graph、JSON-LD 和公开索引输出。
- 更新内容相关测试、OpenAPI 发布契约、生成客户端类型和 OpenSpec 验收任务。
- 预计无需删除历史数据库字段。若后续确认所有内容类型都不再需要审核，再单独规划数据库清理变更。
