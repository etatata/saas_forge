# Spec Delta

## Purpose

规定一个 SaaSForge 部署在三种私有对象存储之间整体切换时，管理者如何接管已有文件，以及所有工作空间中的用户如何通过原有文件引用继续上传、预览和下载。适用范围覆盖通过项目文件服务执行的后台任务。

## ADDED Requirements

### Requirement: Single project file backend

系统 SHALL 支持 AWS S3、Cloudflare R2 和阿里云 OSS 各自独立作为项目业务文件后端。全部工作空间、文件类型、界面语言与后台业务任务 MUST 共用唯一的生效目标。服务在目标故障时 MUST 报告不可用。

#### Scenario: Deploy with one provider

- **WHEN** 项目只提供三家中任意一家的有效业务文件配置
- **THEN** 项目可启用文件服务，所有空间的已授权上传、读取、签名、删除及文件任务仅访问该目标

#### Scenario: Active storage is unavailable

- **WHEN** 生效目标超时、限流或拒绝服务，即使仍保存其他供应商的配置
- **THEN** 文件操作返回相应的不可用结果，其他云收到的业务文件请求数为零

### Requirement: Verified storage configuration

系统 MUST 在启用候选配置前用专属测试对象验证私有访问、不可覆盖写、实际内容回读和删除。探测结果 MUST 对应实际发布的配置及凭据版本。配置权限、审计、并发版本检查、敏感操作验证及脱敏遵循平台配置中心规范。

#### Scenario: Probe fails or candidate changes

- **WHEN** 探测失败、候选桶或凭据发生变化，或操作者没有配置权限
- **THEN** 发布被拒绝，当前目标继续生效；未经授权的请求不会触发探测，响应与审计均不暴露密钥或签名地址

### Requirement: Manual whole-project cutover

项目管理员 SHALL 自行备份、复制及核对历史文件，保留项目相对对象键。系统 MUST 在旧目标停止受理业务、在途文件写入已完成或终止、旧访问授权已排空或失效后，才允许管理员确认并整体发布。应用 MUST 将迁移范围限于业务文件，禁止自动跨云复制和清理源桶。

#### Scenario: Upload or signed access is outstanding

- **WHEN** 管理员进入维护窗口时，仍有在传视频、运行中的文件任务或可用的旧签名链接
- **THEN** 系统停止接纳新文件操作及签发旧链接，允许已受理工作受控收尾或取消；旧会话不能在目标云续传，尚未排空时无法确认完成切换

#### Scenario: Switch after manual copy

- **WHEN** 管理员完成最终复制并确认发布，随后撤除应用对旧桶的访问权限
- **THEN** 多个 workspace 的旧图片、附件、视频可经原引用在目标云访问，新文件与删除也只访问目标云，源桶内的备份由管理员保管

#### Scenario: Rollback after writes on the target

- **WHEN** 新目标已发生上传、覆盖版本或删除，管理员选择回到此前的目标
- **THEN** 系统再次进入整体切换流程，由管理员对齐新增、变更和删除后确认，成功时生成新的生效版本和审计记录

### Requirement: Coordinated runtime activation

文件操作 MUST 受项目当前配置版本及维护状态约束。仍持旧快照的 API 或 Worker MUST 暂停相关操作。并发发布、重试、进程重启及配置中心通用回退入口 MUST 遵守相同约束。

#### Scenario: Some processes have stale configuration

- **WHEN** 切换已提交，一个 API 实例刷新失败，或 Worker 收到携带旧版本的延迟任务
- **THEN** 该实例拒绝旧版本文件操作，Worker 核对业务状态与文件版本后重试或结束过时任务；源桶无新业务请求，目标桶的有效对象不会被过时清理任务删除

#### Scenario: Cutover is interrupted or repeated

- **WHEN** 服务在维护期间重启，或管理员并发、重复提交同一次切换
- **THEN** 系统从已持久化的阶段恢复，同一请求返回同一结果，过期版本冲突被拒绝，全项目至多一个目标生效

### Requirement: Stable logical file identity

已授权文件 MUST 按项目当前目标和稳定逻辑键定位。目标对象缺失时系统 MUST 保留业务引用并返回可识别的缺失状态。对于无法确认的历史键和内容完整性错误，系统 MUST 阻止误读、覆盖和删除。

#### Scenario: Missing file is copied later

- **WHEN** 某已登记文件遗漏在手工复制清单之外，管理员随后按原逻辑键补齐正确内容
- **THEN** 授权用户先看到当前存储缺少文件，补齐后同一文件 ID 可再次用于访问；两个阶段均不查询旧云

#### Scenario: Historical location is ambiguous

- **WHEN** 历史物理位置为空或记录有冲突，且无法可靠恢复该文件的逻辑键
- **THEN** 系统保留原记录并报告需人工核对，在映射确认前不推测对象位置或执行删除

### Requirement: Private and verifiable file transfer

文件服务 MUST 校验空间权限，签发绑定用途、对象及期限的短期授权，按上传意图核对媒体类型、实际字节数与 SHA-256 后才发布不可覆盖的文件版本。三家 MUST 支持单次上传、分片重试与取消，以及授权的视频范围读取。

#### Scenario: Large video completes after a part retry

- **WHEN** 已授权用户分片上传超过现有单次上传通道容量的视频，其中一片失败后重试，并重复提交完成请求
- **THEN** 最终只发布一个经验证的版本，播放器可按字节范围读取并拖动；取消或过期的上传回收未完成分片且不产生可见文件

#### Scenario: Unauthorized access or corrupted upload

- **WHEN** 跨 workspace 请求文件或客户端提交的类型、长度、摘要与实际对象不一致
- **THEN** 越权请求无法获知对象存在性或取得签名，校验失败的上传不成为可见文件，已发布版本不会被重传覆盖
