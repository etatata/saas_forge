# 后端架构收敛实施证据

## 基线

- OpenSpec 变更：`backend-architecture-convergence`
- 实施提交：`3fce21d`、`deb3703`、`7511645`、`e06b975`、`2b60e88`、`83bd9c5`、`6a44205`、`bbd4d1a`、`9ea4787`、`f4f9bc0`、`a8567de`、`44a7c9b`、`b8239e2`
- 记录时间：2026-11-25，Asia/Shanghai
- 数据库方案：PostgreSQL、pgx v5、SaaSForge migrations

## 已通过

- `openspec validate backend-architecture-convergence --strict`
- `GOCACHE=/tmp/saasforge-boundary-final3 bash scripts/check-domain-imports.sh`
- `GOCACHE=/tmp/saasforge-types-final3 bash scripts/check-domain-types.sh`
- `bash scripts/test-domain-imports.sh`，包含 admin monitoring 只读端口和反向依赖用例
- `bash scripts/test-database.sh`，隔离 PostgreSQL 迁移、重放、drift、回滚、并发迁移和 pgx 事务测试通过
- `bash scripts/smoke-processes.sh`，User API、Admin API 和 Worker 缺少数据库配置时均快速失败
- `GOCACHE=/tmp/saasforge-full-internal go test ./internal/...` 在允许本地监听的执行环境中通过
- `pnpm install --offline --frozen-lockfile` 从本地缓存恢复锁定 Node 依赖
- `pnpm check` 完整通过，包含 SaaSForge OpenAPI、生成类型、后端聚焦测试和 Web 检查
- 最新 Admin credits/refund/step-up 接线后的 `GOTMPDIR=/tmp/go-tmp pnpm check` 仍完整通过
- 最新 Admin price publication 接线后的 `GOTMPDIR=/tmp/go-tmp pnpm check` 仍完整通过
- `pnpm contracts:bundle:saasforge`、SaaSForge `openapi-typescript` 生成和 `--check` 通过，bundle 已提交为 `92c88c7`
- `pnpm test:browser` 的 lifecycle 10 项通过。主链路 fixture 在编译阶段因历史 fixture 依赖已删除的 `internal/accesspolicy` 包失败，失败日志已保留在 `.local/browser-mainline/2026-11-25T22-33-42.325Z-64029/fixture.log`。
- `GOCACHE=/tmp/saasforge-vet3 go vet ./internal/...`
- 聚焦 `go test` 覆盖 provider、bootstrap、credits、database、HTTP API、identity infra、notification 和 payment
- credits reservation SQL 测试覆盖行锁、追加账本、结算退款和释放回收
- credits 预占在并发幂等键冲突时会重新读取并锁定现有 reservation，payload 不一致会拒绝
- `go test -tags=integration ./internal/credits/store` 已在临时 PostgreSQL 中通过并发预占和事务回滚场景
- `TEST_DATABASE_PACKAGE=./internal/content/store ... -tags=integration` 已在临时 PostgreSQL 中通过 content publish、admin audit、admin operation 连接重建恢复场景
- 同一临时 PostgreSQL 的 `pgx.Tx` content/admin 写入回滚场景通过，确认跨模块事务原子性
- sqlc Docker 生成器 `sqlc/sqlc:1.27.0` 已重新生成 pgx `dbgen` 查询、模型和 DBTX 文件，生成结果已通过 dbgen、vet、内部测试和 `pnpm check`
- notification store 测试覆盖 claim lease、PostgreSQL 秒数 interval、投递回执和过期重排队
- notification 显式消息 ID 的 payload 冲突会返回幂等冲突错误
- payment store 测试覆盖订单幂等、webhook 幂等记录和处理标记
- OAuth 测试覆盖 provider subject、state、PKCE 参数和 redirect allowlist
- Admin HTTP 测试覆盖签名会话、双提交 CSRF 和审计 actor
- Admin provider activation 已通过 `ai_providers` 主责 repository 写入，并保留审计记录
- payment durable service 已通过语义 repository 接入 checkout、webhook、完成和退款
- `admin_operations` 已加入 canonical migration，使用唯一幂等键记录后台操作
- `0013_legacy_media_ai_snapshot.sql` 已为旧 filevault/AI 关系增加通用快照，并在兼容列存在时转换 `file_replicas` 到 `storage_objects`
- Admin 敏感写操作已支持配置化 `ADMIN_STEP_UP_SECRET`，并覆盖缺失和有效 step-up 测试
- Admin credits adjustment 和 refund 路由已通过语义 ports 接入 credits/payment durable service，并记录 operation 与 audit
- Admin price publication 已通过 AI provider repository 关闭旧价格版本并写入新 `ai_prices` 版本，路由测试已通过
- bootstrap 已根据 `OPENROUTER_ENDPOINT`、`REPLICATE_ENDPOINT`、`FALAI_ENDPOINT`、`BAILIAN_ENDPOINT` 装配 HTTP provider adapter，未配置时保留稳定 configured adapter
- provider 测试覆盖 OpenRouter、Replicate、fal.ai、Bailian 的稳定 key 和 HTTP 生命周期入口
- `a84ddab` 为 notification outbox 增加按消息 ID 的 canonical 读取和真实邮件投递入口，成功后写入 delivered 回执，发送失败写入 retrying 回执；bootstrap 支持 Resend 和 SMTP adapter 装配
- `Runtime.Ready` 现在检查持久化 repository 组合，生产环境强制配置 R2 endpoint、bucket 和邮件 sender。聚焦测试使用 `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-saasforge go test ./internal/platformruntime ./internal/bootstrap ./internal/notification/store -count=1`
- 在允许本地临时监听的执行环境中，基线 `0c7edff` 执行 `node /Users/ll/.cache/node/corepack/v1/pnpm/10.33.0/bin/pnpm.cjs check` 通过，覆盖 OpenAPI、后端、平台 runtime 和 Web 检查；受限 sandbox 的同一命令仅因 `TestServeHTTPStopsWhenContextIsCanceled` 无法绑定 `127.0.0.1:0` 失败。
- `fd9b12c` 在 0010、0013 快照基础上增加 0014 历史转换审计，记录源行数、checksum、转换计数和 unresolved issue，并在隔离 PostgreSQL 中通过重放幂等验证。`files`、`file_versions` 和 `upload_sessions` 仍进入 manual mapping issue，生产旧表查询入口仍待后续收敛。
- `43f281a` 增加 subscription 语义 repository、durable service 和状态重拉接口。`047e673` 将 durable subscription、R2 provider-neutral remote 和生产 R2 readiness 接入 bootstrap/runtime。订阅 store 和 R2 配置聚焦测试通过。
- `255c7c5` 为 subscription reconciliation 增加已知状态集合校验和 canceled 终态回退保护，状态机测试通过。
- 在基线 `255c7c5` 加入 `fd9b12c`、`9058a83`、`ec95f75`、`df9de3c`、`73b32bd`、`c0b7f99` 和 `047e673` 后，提升权限执行 `node /Users/ll/.cache/node/corepack/v1/pnpm/10.33.0/bin/pnpm.cjs check` 通过，平台 runtime、User API 窄 identity ports、subscription store 和 R2 配置均通过。
- 同一基线执行 `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-final go vet ./internal/...` 和 `git diff --check` 通过，`openspec validate backend-architecture-convergence --strict` 通过。
- 同一基线执行 `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-all go test ./internal/...` 通过，包含 identity port、subscription store/usecase、R2 storage、platformruntime 和 workspace 全量内部测试。
- `cc72733`、`1fe52f9` 将 workspace/usecase、workspace 根包和 workspace permissions 收敛到同一 Role 与 Allows/CanGrantRole 策略入口，`go test ./internal/workspace/...` 通过。subscription durable service 和状态机已在 `43f281a`、`255c7c5` 验证。
- 基线 `1f4a3a6` 执行 `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-final2 go test ./internal/...` 通过，OpenSpec 严格校验和 `git diff --check` 也通过。
- `dff8bfa` 将 subscription reconciliation provider port 接入 durable service 和 River subscription handler，支持 `SUBSCRIPTION_STATUS_ENDPOINT` 与 bearer token 配置，聚焦 bootstrap、platformruntime 和 subscription 测试通过。AI、payment 和 R2 handler 仍未全部接入，因此任务 4.3 保持未完成。
- `2420023` 将 `NewModules()` 限制在无 runtime 的测试兼容构造器，`NewRouterWithRuntime` 只接收已装配 Modules，消除生产路由内部模块创建路径。platformruntime 聚焦测试通过，完整门禁中的本地监听限制仍保留原记录。
- `75327bf` 增加 payment provider port、pending order 查询、状态重拉和 River payment handler，支持 `PAYMENT_STATUS_ENDPOINT` 与 bearer token 配置。payment、bootstrap 和 platformruntime 聚焦测试通过。AI 与 R2 handler 尚未全部接入，任务 4.3 继续保持未完成。
- `a6bd831` 根据已验证的 bootstrap、R2、邮件、provider 和 runtime 路由组合根接线关闭 OpenSpec 任务 4.1。
- payment provider 接线后，`GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-payfull go test ./internal/... -run '^$'` 全量内部编译检查通过，最新 `pnpm check` 也通过。
- `TEST_DATABASE_PACKAGE=./internal/database TEST_DATABASE_FIXTURE_MODE=clone bash scripts/test-database.sh -run TestLegacyConversionAuditMapsRowsAndReplays -count=1` 通过，确认 0001-0009、历史表装载、0010-0014 转换、审计计数和删除 tracking 后重放幂等。
- `df9de3c` 拆分 identity usecase 的 Registration、Session、OAuthState ports，User API 通过窄端口装配，identity port surface 增加 Auth、Registration、Profile、Admin、Notification 语义接口。`c0b7f99` 完成 runtime 窄端口接线。workspace 与 legacy store 全量迁移仍未完成。

## 环境限制与未完成项

- 受限 sandbox 中的完整 `go test ./internal/...` 会因本地监听权限失败。提升到允许本地监听的执行环境后，该命令已通过。
- 根 `pnpm contracts:generate` 生成的是通用 root client。SaaSForge bundle 和专属 client 已单独生成并执行新鲜度检查。
- sqlc 可执行文件及可下载的 sqlc module 不可用，生成查询新鲜度尚未重新生成验证。
- 历史转换审计已覆盖来源计数、checksum、可映射行和 unresolved issue。`files`、`file_versions`、`upload_sessions` 仍需要人工映射规则，identity、workspace、filevault 生产旧表查询入口仍待迁移。
- 浏览器主链路审计确认 `scripts/browser/mainline-fixture_test.go` 依赖 10 个已删除历史包，`mainline.spec.mjs` 仍覆盖旧 workspace、AI call、video task 和 report API，而当前 User API、Admin API 和 runtime 已不再提供这些接口。该 blocker 需要整体迁移 fixture/spec，不能通过替换单个 import 关闭，任务 5.4 继续保持未完成。
- River AI、payment、subscription 和 R2 handler 仍需要接入实际业务 usecase。当前 runtime 对未配置外部能力返回明确的 `ErrHandlerUnavailable`，邮件 handler 已完成真实 outbox 投递链路。

失败项保留在本记录中，后续通过结果需追加新的证据记录。
