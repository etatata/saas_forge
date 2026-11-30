# Spec Delta

## Purpose

为 SaaSForge 提供可配置的 Cloudflare R2 和 AWS S3 私有对象存储，使管理员能够安全切换新写入后端，同时保持已有对象的物理位置、完整性和授权访问边界。

> 本文记录配置中心原变更的存储行为。当前业务文件规划由[项目整体切换规范](../../../switch-project-file-storage/specs/storage-backends/spec.md)接替。旧版按历史位置读取的场景仅用于追溯原变更。

## ADDED Requirements

### Requirement: R2 and AWS S3 backends

系统 SHALL 支持 Cloudflare R2 和 AWS S3 两种对象存储后端。后端配置 MUST 包含 provider、bucket、region、endpoint、prefix、path-style 和受保护的凭据引用，并按 provider 校验字段组合。

#### Scenario: Valid R2 backend is saved

- **WHEN** 管理员提交包含 R2 endpoint、auto region、bucket 和凭据引用的配置
- **THEN** 系统保存草稿并显示脱敏后的后端信息

#### Scenario: Invalid AWS S3 endpoint is submitted

- **WHEN** 管理员提交缺少 region 或使用不安全 endpoint 的 AWS S3 配置
- **THEN** 系统拒绝保存并指出具体字段错误

### Requirement: Backend probe before publish

后端发布 MUST 在提交当前路由前验证凭据、bucket 访问权限、私有对象读写、条件写入、摘要回读和清理能力。探测失败 MUST 保持原路由和原配置不变。

#### Scenario: Storage probe succeeds

- **WHEN** 管理员发布已通过探测的 R2 或 AWS S3 后端
- **THEN** 系统原子发布新路由版本并让后续新写入使用目标后端

#### Scenario: Storage probe fails

- **WHEN** 目标后端无法完成探测或摘要回读不一致
- **THEN** 系统拒绝发布，不修改当前路由，也不删除已有后端配置

### Requirement: Immutable physical placement

每个已发布对象 MUST 保存 provider、backend ID、bucket、region、object key、摘要、字节数和写入路由版本。历史对象 MUST 按保存的物理位置读取，路由切换不得隐式改变其后端。

#### Scenario: New write after backend switch

- **WHEN** 当前路由从 R2 切换到 AWS S3 后创建新对象
- **THEN** 新对象记录 AWS S3 的物理位置和当前路由版本，之前的 R2 对象仍从 R2 读取

#### Scenario: Referenced backend is disabled for writes

- **WHEN** 管理员停止某后端的新写入但仍有对象引用
- **THEN** 系统继续允许已授权的历史对象读取，并拒绝新的写入路由到该后端

### Requirement: Private presigned access

私有对象的上传和下载 MUST 使用短期 SigV4 presigned URL。响应不得暴露长期凭据、secret、未授权 object key 或公开 bucket URL。

#### Scenario: Authorized upload intent is signed

- **WHEN** 已授权 workspace 成员请求有效上传意图的签名地址
- **THEN** 系统返回绑定对象、大小、content type、摘要和过期时间的短期 PUT 地址

#### Scenario: Unauthorized object is requested

- **WHEN** 用户请求其他 workspace 或已撤销对象的访问地址
- **THEN** 系统拒绝请求且不返回 object key 或签名地址

### Requirement: Provider-neutral integrity

R2 和 AWS S3 的写入 MUST 使用不可覆盖条件，并在发布前后校验 SHA-256 和字节数。重复写入同一不可变对象时系统 MUST 返回稳定的已存在或幂等结果。

#### Scenario: Immutable object is overwritten

- **WHEN** 对象 key 已存在且请求再次写入不同内容
- **THEN** 系统拒绝覆盖并保持原对象内容和摘要不变

#### Scenario: Provider returns corrupted bytes

- **WHEN** 读回对象的字节数或 SHA-256 与记录不一致
- **THEN** 系统将该副本标记为不可用并按已有副本恢复策略处理
