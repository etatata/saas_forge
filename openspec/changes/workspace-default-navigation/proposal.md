# Proposal

## Why

用户端当前在控制台首页、AI、Credits 和账单入口反复展示空间列表，登录后也需要再次点击进入控制台。空间选择成为日常操作的必经步骤，降低了默认工作流的连续性。现有后端已经保存用户默认空间并提供幂等解析逻辑，适合将空间选择收敛到空间设置。

## What Changes

- 增加用户级默认空间解析契约，复用现有 `default_workspace_id`、可访问空间回退和个人空间初始化逻辑。
- 增加在空间设置中更新默认空间的用户 API，并在目标空间成员校验通过后持久化偏好。
- 登录、OAuth 和魔法链接完成后自动进入默认空间的 AI 目录。
- 将 `/[locale]/app`、AI、Credits 和账单等无空间入口重定向到默认空间对应页面。
- 将用户端工作区菜单统一指向默认空间，空间设置保留空间列表和切换能力。
- 从侧边栏和空间设置内部导航中隐藏“团队与访问”，保留现有直接路由和服务端权限边界。
- 为默认空间失效、无可访问空间、解析失败和跨空间设置增加明确状态与验收场景。

## Capabilities

### New Capabilities

- `workspace/default-selection`: 定义默认空间的解析优先级、持久化切换、失效回退和访问控制。
- `workspace/default-navigation`: 定义登录后默认空间入口、无空间路由重定向、菜单目标和空间设置中的唯一切换入口。

### Modified Capabilities

当前 `openspec/specs/` 没有已发布的主规范文件，本变更不创建已有能力的 delta。

## Impact

- User API 和 OpenAPI 源契约增加默认空间读取与切换能力，生成 TypeScript 类型和客户端随之更新。
- `backend/internal/workspace`、`backend/internal/httpapi/user` 和用户身份边界需要接入同一事务和成员校验。
- `apps/web` 用户端认证回调、`UserBoundary`、控制台入口、`UserSidebar` 和空间设置页面需要调整。
- 现有 workspace-scoped API、成员权限、CSRF 和会话边界继续作为访问控制基础。
- 页面映射、任务清单和追溯关系新增到本变更的补充文档中。
