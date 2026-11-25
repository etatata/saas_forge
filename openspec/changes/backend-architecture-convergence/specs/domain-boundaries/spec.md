# Spec Delta

## Purpose

为 SaaSForge 固定领域主责、语义端口和 provider/filevault 适配边界，避免业务规则和 SQL 跨域泄漏。

## ADDED Requirements

### Requirement: Domain ownership

每个业务表 SHALL 只有一个主责领域写入。领域根包和 usecase MUST 不导入 Gin、SQL 类型、供应商 SDK 或其他领域 store。跨域 SQL 只能经主责领域 query port 或受控只读视图。

#### Scenario: Unauthorized table write

- **WHEN** 非主责模块尝试写入另一领域表
- **THEN** domain checker 拒绝构建并指出主责领域和允许的语义端口

#### Scenario: Semantic cross-domain call

- **WHEN** AI execution 需要预占 credits 或写入文件对象
- **THEN** 它调用 credits 和 filevault 语义 port，并在同一授权事务中完成确认

### Requirement: Provider isolation

AI execution SHALL 通过 ProviderAdapter 支持提交、查询、取消、回调验证、结果获取、用量归一化和错误分类。供应商 SDK、密钥和原始状态 MUST 不得泄漏到用户端协议。

#### Scenario: Unknown provider result

- **WHEN** 已提交供应商请求但网络中断使结果未知
- **THEN** 运行进入 `reconciliation_required`，系统禁止直接创建第二个供应商请求

### Requirement: Identity and workspace separation

identity.Service SHALL 是身份和会话主责，workspace SHALL 维护成员、邀请、角色和权限。workspace 只能通过 actor port 获取当前身份。

#### Scenario: User session accesses admin

- **WHEN** 普通用户会话请求 Admin API
- **THEN** 系统在 handler/usecase 边界拒绝请求，不泄露后台资源
