# Proposal

## Why

SaaSForge 的运行配置目前分散在环境变量、bootstrap、identity 和后台内存配置中。对象存储、邮件和 OAuth 无法由管理员统一维护，修改凭据需要改部署配置并重启服务，也缺少版本、回退、探测和完整审计。现在需要建立一个受权限保护的运行时配置中心，把 R2、AWS S3、邮件和 Google OAuth 接入同一套配置生命周期，同时保留数据库连接、根密钥和服务地址等启动引导项的外部注入边界。

## What Changes

- 建立按 namespace 管理的强类型平台配置中心，支持草稿、校验、探测、发布、回退、版本和审计。
- 增加 Cloudflare R2 与 AWS S3 的统一对象存储配置和运行时切换能力。
- 增加 Resend 与 STARTTLS SMTP 的邮件配置、凭据更新、发送测试和运行时刷新能力。
- 增加 Google OAuth/OIDC 配置，包括 client ID、secret reference、issuer、scope 和 redirect allowlist，并支持运行时刷新。
- 增加平台参数和功能开关的扩展入口，保持每个领域拥有自己的 schema、校验和适配器。
- 增加配置凭据的 secret reference 或加密存储，后台读取只返回脱敏信息，日志和审计不得包含明文凭据。
- 增加 Admin API、权限、step-up、CSRF、幂等键、乐观并发检查和后台配置页面。
- 增加跨 API 与 Worker 的配置快照加载、版本通知、原子刷新和 readiness 状态。
- 保留数据库连接、根加密密钥、会话签名密钥、服务地址和前端 Origin 等启动引导配置的环境或 Secret Manager 来源。
- **BREAKING** 运行时可更新配置的生效来源改为数据库发布版本。环境变量只作为启动引导或缺少数据库配置时的兼容导入来源。
- 扩展配置中心以独立管理 OpenRouter、Replicate 和 fal.ai 的连接与凭据。首版每家一个账号，默认直连官方服务。供应商总览展示验证和加载状态，模型、路由、价格与能力目录页面的修复归属 AI 目录。

## Capabilities

### New Capabilities

- `platform-config-lifecycle`: 配置 namespace、强类型 schema、版本、草稿、发布、回退、secret 脱敏、权限、审计和跨进程运行时刷新，含三家 AI 供应商的连接管理。
- `storage-backends`: R2 与 AWS S3 后端、S3-compatible 读写、SigV4 presign、路由切换、物理副本定位和历史对象访问。
- `mail-provider-config`: Resend 与 STARTTLS SMTP 配置、发送测试、outbox 使用新配置和失败恢复。
- `oauth-provider-config`: Google OAuth/OIDC 配置、标准交换适配器、redirect allowlist 和配置发布后的登录行为。

### Modified Capabilities

当前仓库的主规范目录为空，相关能力仍位于其他进行中的 change 中。本 change 通过新增能力规范明确与现有 platform-runtime、admin-console、identity-access 和 notification-email 规范的衔接，不重复维护主规范字段。

## Impact

- 后端新增 platform config repository、secret 保护、namespace 校验器、运行时 registry 和 Admin API。
- filevault 复用现有 provider-neutral port，并将 R2 remote 抽成 R2/AWS S3 共用适配器。
- identity 与 notification 需要支持动态 mail sender 和 OAuth provider registry。
- PostgreSQL 增加配置版本、当前指针、secret reference 和存储后端/路由事实。
- OpenAPI 源契约、生成的 TypeScript client、Admin 权限目录和后台导航需要同步更新。
- bootstrap、User API、Admin API 和 Worker 需要装配配置快照与刷新通知。
- 需要为脱敏、并发发布、探测失败回滚、跨进程刷新、R2/S3、Resend/SMTP 和 Google OAuth 增加聚焦测试与 E2E 验收。
