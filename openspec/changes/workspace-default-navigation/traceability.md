# Traceability

## Source Baseline

| 来源 | 现状证据 | 本变更覆盖 |
| --- | --- | --- |
| `backend/internal/workspace/repository/canonical.go` | 生产 pgx 解析、设置与成员关系验证 | DEFAULT-001、DEFAULT-002、DEFAULT-003 |
| `backend/internal/identity/infra/pgx_auth.go` | 注册验证与 workspace 服务共用事务 | DEFAULT-001、DEFAULT-002 |
| `apps/web/components/user-console/default-workspace-entry.tsx` | 按默认空间解析结果替换入口地址或展示重试 | NAV-001、NAV-002 |
| `apps/web/components/user-sidebar.tsx` | 工作区菜单读取默认空间，设置页保留当前上下文 | NAV-003、NAV-004 |
| `apps/web/components/workspaces/workspace-settings.tsx` | 空间选择与未保存名称改动 | NAV-003、NAV-004 |
| `apps/web/components/auth/auth-panel.tsx`、`oauth-callback-handler.tsx`、`magic-link-form.tsx` | 三种登录完成后解析同语言深链或默认空间 | NAV-002 |

## Acceptance and Test Mapping

| ID | 行为目标 | 规范位置 | 计划验证 |
| --- | --- | --- | --- |
| DEFAULT-001 | 有效默认空间优先返回 | `workspace/default-selection` / Resolve the default workspace | workspace service test、User API test |
| DEFAULT-002 | 失效指针回退或初始化 | `workspace/default-selection` / Resolve the default workspace | identity workspace test、并发测试 |
| DEFAULT-003 | 默认空间切换校验成员和 CSRF | `workspace/default-selection` / Update the default workspace | User API contract test、跨空间拒绝测试 |
| NAV-001 | 无空间入口进入默认 AI 目录 | `workspace/default-navigation` / Canonicalize unscoped console routes | route test、浏览器主链路 |
| NAV-002 | 登录、OAuth、魔法链接进入默认空间 | `workspace/default-navigation` / Enter the default workspace after authentication | auth flow test、浏览器主链路 |
| NAV-003 | 空间设置持久化切换并更新后续菜单 | `workspace/default-navigation` / Route workspace menus through the default workspace | WorkspaceStore test、sidebar render test |
| NAV-004 | 团队入口隐藏且直接路由仍受保护 | `workspace/default-navigation` / Hide team navigation entry | render test、team authorization test |

## Evidence Status

实现前的证据状态为待验证。实施任务完成后在对应任务中记录命令、基线、环境、起止时间、退出状态和失败复验结果。
