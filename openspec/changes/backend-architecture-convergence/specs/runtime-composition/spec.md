# Spec Delta

## Purpose

为 User API、Admin API、callback 和 River Worker 提供统一、可检查的组合根与生命周期。

## ADDED Requirements

### Requirement: Composed runtime

bootstrap SHALL 装配数据库、事务、repository、provider、R2、邮件和 River。路由 MUST 接收已装配依赖，不能在 handler 或 router 内创建业务模块。

#### Scenario: Runtime readiness

- **WHEN** 服务请求 readiness
- **THEN** 系统检查数据库连接、migration checksum、必要 repository 和外部依赖配置，缺失任一项时返回不可用

### Requirement: Secure admin and OAuth callbacks

Admin API SHALL 验证后台会话、权限、step-up 和真实 CSRF。OAuth callback MUST 校验 code、state、PKCE、redirect allowlist、provider subject、过期和撤销状态。生产 cookie MUST 使用 Secure 且 User/Admin 受众隔离。

#### Scenario: Invalid OAuth state

- **WHEN** callback 使用未知或已使用的 state
- **THEN** 系统拒绝绑定身份，不创建会话并记录安全审计

### Requirement: Recoverable worker lifecycle

River Worker SHALL 使用真实 pgx client 注册 AI、email、payment、subscription 和 R2 handler。job kind 和幂等键 MUST 稳定，worker 停止后未完成任务可按租约恢复。

#### Scenario: Worker restart

- **WHEN** worker 在任务执行中重启
- **THEN** 任务按 lease 和 usecase 状态恢复，不能重复产生支付、供应商请求或通知副作用
