# SaaSForge 运行指南

## 本地启动

1. 复制 `.env.saasforge.example` 并填写本地服务配置。
2. 启动 PostgreSQL、User API、Admin API、Worker 和 Next.js。
3. 只通过显式 migration 命令初始化数据库。

```bash
docker compose -f docker-compose.saasforge.yml up -d postgres
DATABASE_URL='postgres://saasforge:saasforge@localhost:5432/saasforge?sslmode=disable' go run ./backend/cmd/saasforge-migrate
go run ./backend/cmd/user-api
go run ./backend/cmd/admin-api
go run ./backend/cmd/saasforge-worker
pnpm --dir apps/web dev
```

浏览器使用 Google 或 GitHub 登录时，在 User API 设置对应的 `GOOGLE_OAUTH_AUTHORIZATION_URL`、`GOOGLE_OAUTH_CLIENT_ID`、`GOOGLE_OAUTH_EXCHANGE_URL`，或对应的 `GITHUB_OAUTH_*` 配置。交换地址指向部署方提供的身份交换适配器。将允许使用的完整中英文回调地址以逗号分隔填入 `OAUTH_REDIRECT_ALLOWLIST`。

## 用户端工作空间

登录后可从侧栏进入默认空间的 AI 目录、运行记录、积分或账单。要更改默认空间，打开「空间设置」，在空间列表中选择目标。如果改过当前空间名称，先选择保存、放弃或取消切换。之后从控制台首页或原有书签进入时会打开新默认空间。若空间权限发生变化，重新进入控制台会解析当前可访问的空间。

已保存的具体空间深链仍会检查成员权限。团队管理可使用该空间的 `/[locale]/app/workspaces/[wid]/settings/team` 地址。各语言路由、认证跳转与失败状态见[默认空间页面映射](../../openspec/changes/workspace-default-navigation/page-plan.md)。

## 检查

```bash
bash scripts/check.sh
```

检查覆盖 SaaSForge OpenAPI、生成 TypeScript schema、Go 核心模块、River job contracts、locale 消息和 Next.js 类型。

## 迁移

SaaSForge 新迁移位于 `backend/migrations-saasforge`。`cmd/saasforge-migrate` 与 `cmd/saasforge-migrate` 都只执行该基线。API 和 Worker 启动不会隐式执行迁移。

## 服务边界

- User API 使用 `cmd/user-api`，默认监听 `API_ADDR`。
- Admin API 使用 `cmd/admin-api`，默认监听 `ADMIN_API_ADDR`。
- Worker 使用 `cmd/saasforge-worker`，任务类型由 `internal/queue` 注册。
- AI 供应商为 OpenRouter、Replicate 和 fal.ai。
- 空间私有文件使用稳定文件 ID 和短期签名地址。项目在平台配置中心选择 S3、R2 或 OSS，备份目标独立配置。切换与回退步骤见[平台配置运维指南](../development/platform-configuration.md)。
