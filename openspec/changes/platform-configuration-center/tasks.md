# Tasks

## 1. 配置事实与数据库基线

- [x] 1.1 核对 filevault 的 `storage_objects`、物理 replica 和现有迁移的表主责，补齐 canonical placement 迁移与历史对象未知位置盘点，并通过空库迁移、迁移重放和领域边界检查。
- [ ] 1.2 增加配置 namespace 版本、当前指针、secret reference、探测记录和发布审计所需的 PostgreSQL migration，验证重复执行、约束、索引和迁移 checksum。
- [ ] 1.3 实现 namespace schema registry、schema version、默认值、脱敏器和 secret provider 端口，使用表驱动的正向与反向单元测试验证未知字段、错误类型和启动引导字段拒绝。
- [ ] 1.4 实现配置版本 repository、草稿保存、expected revision、幂等发布、回退和审计事务，运行 repository 测试验证并发冲突与重复请求不会改变当前版本。

## 2. 运行时配置装配

- [ ] 2.1 实现按 namespace 加载已发布快照的 runtime registry，验证新快照校验完成后原子替换，构造失败时保留上一快照并暴露目标版本。
- [ ] 2.2 在 User API、Admin API 和 Worker 接入 PostgreSQL NOTIFY 或版本检查刷新机制，验证跨进程发布后各进程最终使用相同的 namespace revision。
- [ ] 2.3 将启动引导配置与运行时配置分开，支持环境变量到缺省 namespace 的一次性导入，验证数据库已有版本不会被环境变量覆盖，并更新配置来源与排障指南。
- [ ] 2.4 扩展 readiness 和结构化指标，验证数据库版本、适配器状态、刷新延迟和失败分类可查询且不包含凭据。

## 3. R2 与 AWS S3

- [ ] 3.1 将当前 R2 S3 client 抽为通用 S3-compatible remote，增加 AWS S3 endpoint、region、path-style 和凭据校验，使用 provider stub 测试 Probe、条件写入、读取、删除、错误分类和重定向防护。
- [ ] 3.2 增加 provider-neutral presign port，使用 AWS SDK SigV4 为 R2 与 AWS S3 生成短期 PUT/GET 地址，验证 workspace、用途、版本、摘要、大小和过期时间绑定。
- [ ] 3.3 将存储路由版本、backend ID 和物理 replica 事实接入 filevault，验证切换后新对象写入目标 backend、历史对象继续从原位置读取、禁写 backend 仍可读取已引用对象。
- [ ] 3.4 增加存储配置的探测、发布、回退和迁移验收，验证探测失败保持原路由、条件覆盖被拒绝、摘要不一致进入不可用状态，并记录脱敏结果。

## 4. 邮件与 Google OAuth

- [ ] 4.1 实现 Resend 与 STARTTLS SMTP 的 typed config、sender registry、TLS/认证探测和显式测试发送，使用 provider stub 验证凭据脱敏、TLS 失败、临时失败和测试地址校验。
- [ ] 4.2 改造 identity 与 Worker 的邮件发送入口，使 outbox 任务读取已发布 sender snapshot，验证 provider 切换不重复创建消息且失败继续遵守既有重试和幂等规则。
- [ ] 4.3 实现 Google OAuth/OIDC provider registry、discovery、token exchange 和现有 exchange endpoint 兼容适配器，验证 client secret 轮换、provider 禁用和配置版本刷新。
- [ ] 4.4 将 OAuth state 绑定 provider、redirect、PKCE verifier 和配置版本，验证 state 过期、重复消费、issuer/subject/已验证邮箱不匹配和客户端身份字段覆盖均被拒绝。

## 5. Admin API 与配置页面

- [ ] 5.1 更新 OpenAPI 源契约，增加 platform-config namespace、版本、草稿、测试、发布、回退、脱敏响应、权限和错误模型，运行 `pnpm contracts:generate` 并通过契约新鲜度检查。
- [ ] 5.2 增加 `platform-config.read` 与 `platform-config.configure` 权限，接入 identity 的后台权限、step-up、CSRF 和 AdminWrite 边界，使用反向测试验证普通用户和无权限管理员无法读取或写入配置。
- [ ] 5.3 实现 Admin API 的读取、草稿、测试、发布、历史和回退入口，验证 expected revision、Idempotency-Key、审计、错误脱敏和外部探测失败回滚。
- [ ] 5.4 实现 `/admin/platform-config` 页面与独立后台导航，按 storage、mail、oauth 和 platform namespace 展示表单、脱敏凭据、探测状态、草稿、发布、历史和回退，运行页面组件与浏览器交互测试。
- [ ] 5.5 更新开发、运维和配置排障文档，补充环境导入、secret rotation、provider probe、版本回退和页面映射，验证文档中的配置字段与 OpenAPI/schema 一致。

## 6. 集成验收与交付

- [ ] 6.1 使用隔离 PostgreSQL、provider stub 和 mail outbox 验证配置版本事务、跨进程刷新、readiness、审计脱敏和服务重启恢复。
- [ ] 6.2 使用受控 R2 与 AWS S3 acceptance 配置验证私有 bucket、SigV4 presign、条件写入、回读摘要、切换后历史对象访问和失败清理。
- [ ] 6.3 使用 Playwright 验证管理员登录、权限、step-up、配置草稿、测试、发布、回退，以及用户上传、邮件触发和 Google OAuth 登录流程。
- [ ] 6.4 在所有实现任务的独立提交集成到稳定基线后，运行 `go test ./...`、`go vet ./...`、迁移检查、领域边界检查、契约生成检查和 `pnpm check`，记录失败复验和最终证据。

## Workflow follow-up

- 实现任务按仓库规则逐项创建独立 Git commit，再更新本文件的任务状态。
- 完成实现和验收后，按 OpenSpec archive 流程归档本 change。
