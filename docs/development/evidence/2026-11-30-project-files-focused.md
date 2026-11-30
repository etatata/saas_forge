# 项目文件存储本地专项验收

2026-11-30，macOS arm64、Go 1.25.5、Node 24.15.0、pnpm 10.33.0。数据库用例使用独立的 PostgreSQL 17 测试环境。云 SDK 的测试请求由本地受控 HTTP 服务处理。

| 覆盖 | 代码与检查 | 结果 |
| --- | --- | --- |
| 三家单独启用 | `78d0c81`，S3、R2、OSS 各自构造 User API 与 Worker production runtime 并检查 readiness | 6/6 通过；显式开启数据库备份时会检查独立备份目标 |
| 旧对象身份 | `589ed68`，`go test ./internal/database -run TestProjectFileKeyBackfill -count=1` | 首次因缺少 0026 迁移失败，补齐后通过（包 1.057s）。原文件 ID、已知前缀、未知 placement、重跑、冲突与不安全键均有断言，schema 镜像逐字节相同 |
| 单一目标与三家 SDK | `a0cefe0`、`214e446`、`e94d0e9`，`go test ./internal/filevault/storage` | 单目标解析、签名必要头、条件写、错误归类、分片完成与取消、带文件名下载通过。OSS 使用原生 OSS 签名 |
| User API 与浏览器客户端 | `7f35dde`、`c18aaaa`、`4f0977f` | API 客户端、生成契约与 Web 类型检查通过。未登录读取、缺少 CSRF 的写入被拒绝 |
| 文件校验和视频 | `05b786c` 的 `go test ./internal/filevault/store -run 'TestProject(VideoPartRetryAndCancellation\|FilesPreserveIdentityAndRejectCorruptStaging)' -count=1` | 隔离库两项通过（包 2.746s）。覆盖同一意图重试、缺件及按原键补齐、越权空间、损坏暂存、超过 32 MiB 的有效 MP4、分片重试与取消 |
| 暂存截止时间 | `150fa02`，`TestSingleStagingCleanupWaitsForOutstandingPut` | 即刻删除仍可签名写入的暂存对象时断言失败；修复后包 2.069s、退出 0。已发布对象与暂存键隔离，最后一份 PUT 授权到期后才清理 |
| 发布时的成员权限 | `388de9e`，`TestWorkerCannotPublishAfterMembershipRemoval` | 收到完成请求后移除成员，再由 Worker 验证。最终文件列表为空；临时 PG 用例 0.44s、退出 0 |

后续提交补充了源版本删除收据、在同一事务接纳上传、独立锁连接池与无效分片清理。原工作进程删除源对象失败时，文件保持隐藏；重试继续操作同一源版本。构造器装配和相关数据库测试在持久化边界调整后位于 `internal/platformconfig/store` 与 `internal/testutil/projectfiles`。

以上包命令的工作目录为 `backend`。专用云桶、生产 CORS/IAM 和真实供应商的传输行为留给 OpenSpec 4.2 验收。
