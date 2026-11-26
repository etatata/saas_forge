# Tasks

## 1. 基线与数据事实源

- [x] 1.1 建立 canonical schema、migration、query、模块和表主责矩阵，并为每个登记项增加正向和反向检查用例。
- [x] 1.2 核对 SaaSForge baseline、sqlc 配置、迁移 checksum 和生成查询，删除生产路径中的旧表查询入口。
- [x] 1.3 编写历史 `merchant_*`、`workspace_memberships`、旧 AI 和旧 filevault 到 canonical 表的一次性前向转换迁移，保存删除前快照和重放证据。
- [x] 1.4 通过空库迁移、迁移重放、schema drift 和表主责检查后，为本组创建独立 Git commit。

## 2. 持久化与事务收敛

- [x] 2.1 将生产数据库访问统一为 pgx v5、`pgxpool.Pool`、`pgx.Tx` 和 sqlc 生成查询，补齐 identity、workspace、credits、subscription、payment、AI、filevault、notification、content 和 admin repository。
- [x] 2.2 建立模块语义事务端口，禁止领域 usecase 接收 concrete transaction 或直接导入 SQL 类型。
- [x] 2.3 实现 credits 追加账本、预占状态机、行锁、幂等 payload 校验和余额重算，并覆盖并发预占和回滚。
- [x] 2.4 实现 payment order、webhook、checkout、退款和 notification outbox 的幂等、claim lease、visibility timeout、重试和投递回执。
- [x] 2.5 为 content、admin config、admin operations 和审计增加持久化 repository，验证数据库重启恢复和跨模块原子性。
- [x] 2.6 通过聚焦持久化与事务门禁后，为本组创建独立 Git commit。

## 3. 领域边界重构

- [x] 3.1 让 identity.Service 成为唯一身份主责，拆分 Auth、Registration、Profile、Admin 和 Notification ports，并让 workspace 只通过 actor port 获取身份。
- [x] 3.2 统一 workspace 角色与权限策略，分离 payment 和 subscription 状态机，补齐语义端口和状态测试。
- [x] 3.3 增加 `ai/execution/usecase`，通过 provider、credits、filevault、queue 和 notification ports 编排运行、attempt、计量和结果。
- [x] 3.4 将 Bailian、OpenRouter、Replicate 和 fal.ai HTTP 实现放入 provider adapter，补齐提交、查询、取消、回调验证、用量归一化和错误分类。
- [x] 3.5 将 filevault Location、Receipt、WriteGuard 移入中立 port，统一 notification 事件入口，生产路径删除内存 Auth、credits、subscription、outbox、content 和 admin config 实现。
- [x] 3.6 通过领域 import/type、跨域 SQL 和状态机门禁后，为本组创建独立 Git commit。

## 4. 组合根、HTTP 和 Worker

- [x] 4.1 新增 bootstrap 组合根，装配数据库、事务、repository、provider、R2、邮件和 River，移除路由内部 `NewModules()`。
- [x] 4.2 拆分 User API、Admin API、callback 和 middleware，统一超时、SIGTERM、优雅关闭、数据库关闭和 Worker 停止。
- [x] 4.3 实现 readiness 的数据库连接、migration checksum、必要 repository 和外部配置检查，并接入真实 River job handler。
- [x] 4.4 实现 Admin 后台会话、权限、step-up、真实 CSRF、供应商/价格/credits/退款 usecase 和审计。
- [x] 4.5 实现 OAuth code、state、PKCE、redirect allowlist、provider subject 绑定、过期撤销检查及 User/Admin cookie 隔离。
- [x] 4.6 通过 runtime、HTTP、callback 和 Worker 聚焦门禁后，为本组创建独立 Git commit。

## 5. 契约、边界与端到端验收

- [x] 5.1 恢复 domain import/type checker，覆盖真实正向和反向用例以及跨域 SQL 约束。
- [x] 5.2 增加 identity、workspace、credits、payment、AI execution、notification、filevault 和 content 的状态机、事务、租约和恢复测试。
- [x] 5.3 重新生成 OpenAPI bundle 和 TypeScript client，执行契约新鲜度检查。
- [ ] 5.4 使用隔离 PostgreSQL、provider stub、R2 stub 和 mail outbox 执行邀请注册、OAuth、checkout、webhook、订阅重拉、credits 预占、AI 回调与轮询、文件上传、内容发布和后台处置 E2E。
- [x] 5.5 通过 `go vet ./internal/...`、`go test ./internal/...`、迁移检查、边界检查、契约生成检查和 `pnpm check` 后，为本组创建独立 Git commit。

## 6. 文档与交付

- [x] 6.1 更新本变更 traceability、验证证据、开发和运维指南，记录失败复验和环境条件。
- [x] 6.2 重新核对 V1.1 已完成任务的源码、配置、测试和启用证据，不覆盖历史失败记录。
- [ ] 6.3 在最终稳定基线完成全部门禁并创建文档和交付 Git commit。
