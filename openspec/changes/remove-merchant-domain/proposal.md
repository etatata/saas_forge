# Proposal

## Why

SaaSForge 当前同时保留 merchant 身份域、旧用户端兼容入口和 canonical user 数据模型，导致认证、契约、Admin 权限、配置和前端 surface 维护两套语义。现有 `migrate-merchant-surface` 只完成旧业务页面迁移，没有完成身份域收敛。

## What Changes

- **BREAKING** 将运行时身份域、User API 响应和前端 surface 从 `merchant` 改为 `user`。
- **BREAKING** 将 Admin 用户管理接口、权限、类型和审计动作改为 `user.read`、`user.manage` 和 `/admin/users`。
- **BREAKING** 删除 `(merchant)` 路由组、merchant 兼容组件、旧 URL 跳转和 merchant API client 语义。
- 新增 canonical 用户资料、头像版本和身份安全字段，并将可映射历史数据迁移到 `users`、`sessions`、`auth_tokens` 和 `workspace_members`。
- 统一 OpenAPI 源契约和生成类型，移除重复的 SaaSForge 契约入口。
- 将运行配置、连接池角色、服务名、邀请链接和当前文案改为 user 语义。
- 保留历史转换 SQL、失败记录和验证证据，并明确标记为 historical-only。

## Capabilities

### New Capabilities

- `user-identity`: 统一用户身份、会话、资料、头像、认证 Cookie 和历史数据迁移行为。
- `user-surface`: 提供 locale 用户端入口、user surface、配置和旧路径失效行为。
- `user-admin-management`: 保留并改名 Admin 用户与 workspace 管理能力。

### Modified Capabilities

- 无。现有 merchant 迁移变更已完成，本变更建立新的 user 领域边界。

## Impact

- 后端影响 `backend/internal/kernel`、`backend/internal/identity`、`backend/internal/httpapi`、workspace 授权、配置和 migration。
- 前端影响 `apps/web/app`、认证边界、用户控制台、Admin 控制台、api-client、脚本和部署配置。
- 契约影响 `contracts/openapi/root.yaml`、组件和生成的 bundle、TypeScript 类型。
- 现有 merchant 会话一次性失效，用户需要重新登录。历史证据和转换事实继续保留。
