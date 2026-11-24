# Spec Delta

## Purpose

为 SaaSForge 提供可重复部署和可恢复运行时，使 API、Worker、数据库、队列、对象存储和基础观测具备明确的边界与验收入口。

## ADDED Requirements

### Requirement: Service boundaries

系统 SHALL 提供独立的 Gin User API、Gin Admin API 和 Go Worker。User API 与 Admin API MUST 使用独立路由、会话受众和权限中间件。

#### Scenario: User API handles user request

- **WHEN** 用户请求认证、订阅或 AI 运行接口
- **THEN** User API 在用户会话和空间权限通过后调用对应模块用例

#### Scenario: Admin API handles operator request

- **WHEN** 管理员请求配置或运营接口
- **THEN** Admin API 在后台会话和后台权限通过后调用对应模块用例

### Requirement: Database baseline

PostgreSQL SHALL 使用从空库开始的 SaaSForge migration 基线。迁移 MUST 可重复检查，业务表的主责和跨域读取方式必须可验证。

#### Scenario: Empty database migration

- **WHEN** 在空 PostgreSQL 数据库执行全部 SaaSForge migrations
- **THEN** 系统创建核心表、索引、约束和 River 所需结构

#### Scenario: Migration is rerun

- **WHEN** 已完成的 migration 再次执行
- **THEN** 系统保持 schema 不变且不重复创建业务事实

### Requirement: River worker recovery

Worker SHALL 通过 River 处理 AI、邮件、支付对账、订阅周期和 R2 任务。任务 MUST 支持租约、有限重试、失败分类和进程重启恢复。

#### Scenario: Worker restarts during job

- **WHEN** Worker 在任务租约期间退出并重新启动
- **THEN** 任务在租约过期后可被重新领取且不会重复提交不可幂等外部请求

#### Scenario: Permanent job failure

- **WHEN** 任务达到不可重试失败条件
- **THEN** 系统保存失败原因、关联资源和运营处置入口

### Requirement: Object storage isolation

R2 对象 SHALL 按空间、用途和版本隔离。私有对象 MUST 通过授权后的短期签名地址访问，数据库备份和 WAL 归档使用独立前缀。

#### Scenario: Authorized file access

- **WHEN** 当前空间成员请求属于本空间的已发布文件
- **THEN** 系统返回短期有效的签名地址

#### Scenario: Unauthorized object access

- **WHEN** 用户请求其他空间或已撤销文件的对象
- **THEN** 系统拒绝请求且不返回 object key

### Requirement: Presigned upload lifecycle

系统 SHALL 为受授权的 workspace 文件创建上传意图、短期签名 URL 和完成校验。上传意图 MUST 绑定用途、版本、大小、content type、摘要和过期时间。

#### Scenario: Authorized upload is completed

- **WHEN** 空间成员在上传意图有效期内完成对象上传，并提交匹配的对象元数据
- **THEN** 系统重新检查空间权限和上传状态，记录对象版本并进入验证或 ready 状态

#### Scenario: Upload intent expires

- **WHEN** 客户端使用已过期、已完成或已撤销的上传意图提交对象或完成请求
- **THEN** 系统拒绝请求，不发布对象，并将未完成对象标记为可清理

#### Scenario: Upload crosses workspace boundary

- **WHEN** 用户使用其他空间的上传意图、对象 key 或完成请求
- **THEN** 系统拒绝请求且不泄露对象 key、文件元数据或上传状态

#### Scenario: Uploaded metadata mismatches intent

- **WHEN** 完成请求中的大小、content type 或摘要与上传意图不一致
- **THEN** 系统拒绝发布对象并记录可追踪的校验失败原因

### Requirement: Runtime observability

服务 SHALL 输出结构化日志、request ID、trace ID、基础指标和敏感字段脱敏结果。日志 MUST 不包含密码、Cookie、供应商密钥和完整外部响应。

#### Scenario: Request is traced

- **WHEN** User API、Admin API 或 Worker 处理一个业务请求
- **THEN** 相关日志、任务和审计事件可以通过 request ID 或 trace ID 关联

#### Scenario: Secret appears in input

- **WHEN** 外部请求或配置包含供应商密钥格式的敏感值
- **THEN** 系统在日志和审计摘要中进行脱敏
