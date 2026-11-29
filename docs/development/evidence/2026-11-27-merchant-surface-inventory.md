# Merchant Surface 迁移盘点

> historical-only

## 基线

- 工作目录：`/Users/ll/work/saas_forge`
- 盘点日期：2026-11-27
- 目标入口：`apps/web/app/[locale]/**`
- 待清理入口：`apps/web/app/(merchant)/**`

## 页面分类

可迁移的通用页面包括认证、邀请、个人账号、空间列表、空间设置、团队、计费和通知。

店映专属页面包括 `assets/**`、`creative/**`、`projects/**`、`works/**`、storyboard、shots 和 marketing request 流程。

## 客户端引用

旧客户端仍使用以下边界，迁移前必须完成 user 语义替换或删除。

- `siteJSON("merchant", ...)`
- `MerchantBoundary`
- `MerchantSessionScope`
- `MerchantSidebar`
- `Surface = "merchant"`
- `onSessionChange("merchant", ...)`
- `/api/v1/workspaces/**` 旧业务路径

店映专属客户端模块包含 `creative-*`、`storyboards`、`storyboard-documents`、`marketing-requests`、`marketing-quotes`、`works`、`materials`、`profiles`、`characters` 和 `system-assets`。

## API 盘点

当前 User API 已登记认证、site-design、checkout、subscriptions、credits 和 AI 占位端点。workspace、member、invitation、notification 和 filevault 用户端端点需要先补齐，再接入 locale 页面。

OpenAPI 生成类型仍包含旧 merchant、creative、storyboard、works 和 marketing 路径。源契约完成收敛后重新生成 bundle 与 TypeScript client。

## 验证命令

```text
find apps/web/app/(merchant) -type f | sort
rg -n 'MerchantBoundary|MerchantSessionScope|MerchantSidebar|siteJSON\("merchant"\)|/api/v1/workspaces' apps packages backend
rg -n 'creative|storyboard|marketing|works|assets' apps/web/app/(merchant) apps/web/components packages/api-client/src
```

盘点结果与本变更的 `page-plan.md`、`traceability.md` 和 `tasks.md` 对应。
