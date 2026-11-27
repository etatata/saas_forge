# Spec Delta

## Purpose

为旧 merchant 入口提供可控的兼容跳转和店映业务下线边界，使用户迁移有明确路径，历史数据和删除操作可审计。

## ADDED Requirements

### Requirement: Legacy auth and workspace redirects

旧认证与空间 URL SHALL 跳转到对应 locale 用户端页面，并保留可验证的返回路径和邀请参数。

#### Scenario: Legacy login redirects

- **WHEN** 用户访问 `/login`
- **THEN** 系统返回带默认或已解析 locale 的 308 跳转，并保留安全的 returnTo。

#### Scenario: Legacy invitation redirects

- **WHEN** 用户访问包含 invitation token 的 `/join`
- **THEN** 系统跳转到 locale 邀请入口并保留 token，不把 token 写入公开索引。

### Requirement: Merchant business retirement

旧 assets、creative、projects、works、storyboard、shots 和 marketing 入口 SHALL 从用户导航和公开页面索引中移除。

#### Scenario: Retired route is requested

- **WHEN** 用户访问已下线的店映业务路径
- **THEN** 系统返回受控迁移提示或 410，且不创建旧业务任务。

#### Scenario: Retired route is indexed

- **WHEN** sitemap、robots 或公开导航生成器扫描用户端页面
- **THEN** 旧店映业务路径不会出现在索引结果中。

### Requirement: Historical data disposition

历史 merchant 数据 SHALL 保留转换快照、checksum、未映射问题和删除前恢复依据。

#### Scenario: Conversion issue exists

- **WHEN** 历史文件或作品无法映射到 canonical 资源
- **THEN** 系统记录稳定问题摘要和保留策略，不静默丢弃原始事实。
