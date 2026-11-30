# Spec Delta

## Purpose

为 SaaSForge 提供站点级设计配置的版本化发布边界，使主题 key、模板 key、locale 和 scope 能够原子变更、可审计、可回滚，并让公开读取与后台管理使用不同的权限和数据契约。

## ADDED Requirements

### Requirement: Explicit site scope

系统 SHALL 为每份站点设计配置声明环境、scope 类型、scope 标识和适用 locale。公开路由 MUST 使用已解析且已授权的 scope 读取配置，不能通过未验证的 URL 参数推断 workspace。

#### Scenario: Global public site resolves configuration

- **WHEN** 用户访问平台公开首页且请求 locale 已受支持
- **THEN** 系统读取当前环境的 global scope 已发布配置

#### Scenario: Workspace site resolves configuration

- **WHEN** 已验证的公开域名映射到 workspace 并请求受支持的 locale
- **THEN** 系统读取该 workspace scope 的已发布配置，不回退到其他 workspace 的配置

### Requirement: Draft and publish lifecycle

站点设计配置 SHALL 支持草稿、待校验、已发布、已撤销和已回滚状态。只有通过设计系统与模板注册表校验的版本才能发布，发布必须原子更新主题 key、模板 key、locale 和版本。

#### Scenario: Valid configuration is published

- **WHEN** 有权限的管理员提交包含有效主题 key、模板 key 和 locale 的配置，并通过所有校验
- **THEN** 系统创建新的发布版本并使主题与模板同时生效

#### Scenario: Partial configuration fails validation

- **WHEN** 配置只包含有效主题但模板 key 不可用，或 locale 不受模板支持
- **THEN** 系统拒绝发布并保留当前已发布版本

### Requirement: Public read contract

公开读取 SHALL 只返回已发布配置的最小字段，包括主题 key、模板 key、版本和 locale。公开响应 MUST 排除草稿、操作者、审计字段、内部入口和未发布 token 内容。

#### Scenario: Public page reads published configuration

- **WHEN** Next.js 服务端请求当前公开 scope 的设计配置
- **THEN** 响应只包含当前 locale 可用的已发布主题 key、模板 key 和版本

#### Scenario: Public request lacks a valid scope

- **WHEN** 公开请求没有有效 scope 或 scope 不存在
- **THEN** 系统使用环境默认已发布配置或返回可缓存的配置缺失错误，不泄露其他 scope 的记录

### Requirement: Admin management boundary

后台配置接口 SHALL 使用独立 AdminSession、角色权限、CSRF 校验和幂等键。用户会话和公开读取接口 MUST 不能创建、修改、预览或发布站点设计配置。

#### Scenario: Authorized admin updates draft

- **WHEN** 具有站点设计管理权限的管理员提交带 CSRF 校验和幂等键的草稿
- **THEN** 系统保存草稿并返回版本状态，不改变公开生效配置

#### Scenario: User session attempts to publish

- **WHEN** 普通用户会话调用站点设计发布接口
- **THEN** 系统拒绝请求且不返回配置草稿或模板入口

### Requirement: Preview isolation

预览 SHALL 使用短期、scope 绑定且可撤销的预览令牌。预览页面 MUST 只在后台权限和令牌同时有效时读取草稿，并输出 noindex 和禁止公开索引的响应标记。

#### Scenario: Valid preview token is used

- **WHEN** 管理员携带未过期且匹配 scope 的预览令牌访问草稿页面
- **THEN** 系统渲染指定草稿并标记为预览，不更新公开缓存或索引

#### Scenario: Preview token crosses scope

- **WHEN** 令牌用于不同 workspace、环境或 locale 的预览请求
- **THEN** 系统拒绝请求且不返回草稿配置、模板入口或版本状态

### Requirement: Versioned audit and rollback

站点设计配置的创建、校验、发布、撤销、预览、回滚和失败 SHALL 记录操作者、scope、locale、主题 key、模板 key、版本、原因、结果和幂等键，并支持回滚到已验证的历史版本。

#### Scenario: Published version is rolled back

- **WHEN** 有权限的管理员回滚到同一 scope 已验证的历史版本
- **THEN** 系统创建新的回滚发布记录，主题与模板原子恢复，并保留原历史版本和审计事件

#### Scenario: Repeated operation uses the same idempotency key

- **WHEN** 同一 scope 的发布或回滚请求以相同幂等键重复提交
- **THEN** 系统返回原操作结果且不重复变更版本、缓存或审计记录
