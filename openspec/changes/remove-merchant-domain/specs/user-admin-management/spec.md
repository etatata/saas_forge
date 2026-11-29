# Spec Delta

## Purpose

保留 Admin 用户和 workspace 管理能力，同时把权限、路径、类型和审计语义统一为 user。

## ADDED Requirements

### Requirement: User administration

Admin 用户管理 SHALL 使用 `user.read` 和 `user.manage` 权限以及 `/admin/users` 路径。

#### Scenario: Read users

- **WHEN** 具有 `user.read` 的 Admin 查询用户
- **THEN** 系统返回脱敏邮箱、workspace 成员关系、邀请记录和最近登录记录

#### Scenario: Disable user

- **WHEN** 具有 `user.manage` 且完成 MFA 重新验证的 Admin 停用用户
- **THEN** 系统提升用户安全版本、撤销用户会话、保留 workspace 数据并写入 user 审计记录

### Requirement: Workspace administration

Admin workspace 查询、限制和解除限制 SHALL 保持原有权限校验、事务锁和审计行为，并使用 user 语义描述。

#### Scenario: Restrict workspace

- **WHEN** 具有 `user.manage` 的 Admin 完成 MFA 重新验证并限制 workspace
- **THEN** 系统在同一事务写入限制状态和 user 审计记录，并阻止新的付费或生成动作

### Requirement: Generic admin capability surface

Admin active surface SHALL 只暴露用户、workspace、订阅支付、credits、通用 AI catalog/execution、内容和平台运营配置。视频任务、营销计划、分镜、镜头、作品复核和系统媒体资产 MUST 不进入默认导航或主契约。

#### Scenario: Vertical admin route removal

- **WHEN** Admin 访问已从 active baseline 移除的视频、营销、分镜、镜头或作品管理路径
- **THEN** 系统返回约定的 404 或退役响应，不执行垂直业务逻辑或写入垂直业务数据

#### Scenario: Provider-neutral capability configuration

- **WHEN** Admin 新建或编辑通用 AI 能力档位
- **THEN** 系统使用能力、模型、provider、路由和价格版本配置，不预填 `video.image_to_video`、`bailian`、`cn-beijing` 或营销视频阶段

#### Scenario: Single admin route tree

- **WHEN** Admin 从 `/admin` 进入后台并打开导航
- **THEN** 系统只使用一棵 Admin 路由树，旧首页和重复兼容入口不会同时注册或覆盖同一路径
