# 默认工作区的服务、客户端与路由专项验收

2026-11-30 在 macOS arm64、Go 1.25.5、Node 24.15.0、pnpm 10.33.0 和本地 PostgreSQL 17 上验证。下表时间均为 UTC。集成基线为 `58cea05`，含工作区状态与设置接口 `5d1bd87`、注册与成员事务 `d90123c`、OAuth 授权地址 `29806d4` 和认证完成导航 `58cea05`。Go 命令自 `backend/` 执行，Node 命令自仓库根执行。

| 命令 | 开始 | 结束 | 退出码与结果 |
| --- | --- | --- | --- |
| `go test ./internal/httpapi/user ./internal/bootstrap ./internal/platformruntime ./internal/identity/infra -count=1` | 03:48:48 | 03:48:55 | 0，四个包通过。此组未设置数据库连接，数据库结果单列 |
| `go test ./internal/workspace/repository -run '^TestDefaultWorkspace' -count=3 -v` | 03:48:55 | 03:49:11 | 0，专用空库中四个测试各通过三轮 |
| `node --test packages/api-client/test/{default-workspace,workspace-store,session-boundary}.test.ts` | 03:48:48 | 03:48:49 | 0，22/22 |
| `node --test apps/web/test/{default-workspace-entry,default-workspace-navigation,user-sidebar-default,auth-form-render,locale-auth-routes}.test.ts` | 03:48:48 | 03:48:50 | 0，21/21 |

## 缺陷复现与修复

- 设置默认空间的 HTTP 测试先得到缺失路由的 404。接入后覆盖当前用户、失效会话、CSRF、目标格式及无权目标。服务端以成员关系决定可写目标。
- PostgreSQL 首次签发邀请报 42P10，写入的冲突目标缺少现有部分唯一索引的谓词。修复后，旧实现接受首份邀请时偏好仍为空，验证已有成员关系的账号时会多建个人空间。两个断言在修复后的注册与成员事务中通过。每次数据库验证均创建临时数据库、执行现行迁移并在结束后删除。
- 数据库专项还覆盖保存后重新解析、跨空间目标拒绝且保留原偏好、失效指针修复、8 个并发请求只产生一个 owner 空间，以及成员移除与用户重新选择同一空间并发时的最终偏好。失去最后一份成员关系会清空偏好，下一次解析创建个人空间。
- API client 和前端路由先因缺少默认空间模块、侧边栏链接仍指向当前空间、切换前未持久化而失败。加上会话内复用、取消、失败重试与保存后的导航逻辑后，前端与客户端专项通过。`pnpm --filter @saasforge/api-client typecheck` 与 `pnpm web:typecheck` 退出 0。
- 使用 Next、Chromium 与浏览器 API 测试夹具运行 `node_modules/.bin/playwright test scripts/browser/user-auth-locale.spec.mjs --workers=1 --timeout=30000 --reporter=dot`。最初 4 项失败、1 项通过，后续复现 React Strict Mode 重复解析与魔法链接跨 locale 返回问题。最终 7/7 通过，用时 7.0 秒，于 03:46:30 结束。
- 契约基线 `ddd83d8` 运行 `pnpm contracts:generate` 和 `pnpm contracts:check`，退出 0。直接访问非默认空间的成员授权由 `7622a32` 的会话边界用例覆盖。

## 既有 identity 测试对照

同样使用从空库执行迁移的 PostgreSQL 17，运行 `go test ./internal/identity -run 'Test.*Workspace' -count=1 -v`。在默认工作区服务改动前的独立 Git 快照 `a8c8a28`（13.869 秒），以及含 `d90123c` 改动的工作区（23.267 秒），均为 3 个顶层端口用例通过、14 个顶层用例失败，退出 1。

- 7 个 `workspaces_test.go` 用例、3 个邀请用例、1 个邀请回滚用例均在旧登录夹具访问 `identity_login_limits` 时收到 PostgreSQL 42P01。
- `TestWorkspaceAccountReadViewsCannotChangeAccountState` 查询旧视图 `identity_workspace_accounts` 时收到 42P01。两个旧 Admin 账号夹具在初始化时收到 `invalid input`。
- 这些测试装配旧版 identity SQL service。现行 User API 使用 `workspace/repository.CanonicalStore` 和 `workspace_members`，其真实 PostgreSQL 结果见上表。以上两个基线的失败均保留原状。
