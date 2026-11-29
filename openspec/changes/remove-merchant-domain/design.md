# Design

## Context

当前生产入口已经有 canonical `users`、`sessions`、`auth_tokens` 和 `workspace_members`，同时 legacy identity service、旧 SQL store、前端 surface、OpenAPI 和配置仍使用 merchant 语义。历史转换已把 merchant_users 和 workspace_memberships 映射到 canonical 表，但用户资料和头像字段还没有完整的 canonical 存储。

## Decisions

### Canonical user runtime

普通用户统一使用 `user` domain。生产认证使用 canonical users、sessions 和 auth_tokens。Admin 继续使用独立的 admin_users、admin_sessions 和 admin API audience。user Cookie 继续使用现有 `saasforge_session` 与 `saasforge_csrf`，Admin Cookie 继续使用 `saasforge_admin_session`。

### One-time cutover

发布时不读取旧 merchant Cookie、旧 API 或旧 URL。旧 merchant session 和 challenge 在迁移中失效，账户、workspace、成员、资料、头像和审计事实写入 canonical 表。

### Profile and avatar schema

在 canonical users 上补充 status、security_version、profile revision、locale 和 avatar version 所需字段，并创建 user avatar versions 表。profile store、avatar store 和安全校验全部使用 canonical 表。

### Admin rename

保留用户查询、用户停用恢复、workspace 查询和 workspace 限制能力。权限改为 user.read/user.manage，路径改为 /admin/users，返回类型和审计 action 使用 User* 语义。

### Contract source

`contracts/openapi/root.yaml` 是唯一完整契约入口。将 `saasforge-root.yaml` 的通用定义合并到主契约和同一生成流程，迁移直接引用 `schema.d.ts`，然后删除重复的 saasforge source、bundle 和 generated type。

### Historical evidence

历史转换 migration、失败记录、旧 merchant 盘点和验证证据继续保留。active source、runtime、配置、当前契约和当前文案执行 merchant 清零检查，历史路径列入明确排除清单。

## Migration Sequence

1. 添加 canonical user profile/avatar/security migration，并验证 legacy conversion 前置条件。
2. 先补 user domain、User API、Admin user management 和契约失败测试。
3. 迁移前端 locale surface、api-client、配置和文案，删除旧 `(merchant)` 入口。
4. 删除 legacy identity store/runtime merchant 查询，清理生成文件和 active imports。
5. 运行聚焦门禁和完整工程门禁，记录历史证据与当前清零结果。
