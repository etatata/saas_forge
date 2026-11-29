# Merchant Surface 转换复验

> historical-only

## 范围

- OpenSpec 变更：`migrate-merchant-surface`
- 任务：5.1
- 复验时间：2026-11-29，Asia/Shanghai

## 结果

`legacy_conversion` 审计测试在当前 `saasforge.local/backend` module path 下通过。测试覆盖历史快照、source checksum、可映射行计数、`manual_mapping_required` 问题和删除 migration tracking 后的幂等重放。

```text
cd backend
go test ./internal/database -run TestLegacyConversionAuditMapsRowsAndReplays -count=1
PASS
```

隔离数据库脚本的 Docker 入口已尝试执行，但当前执行环境拒绝访问本机 Docker socket。该环境限制没有改变 Go 测试结果，也没有覆盖 Docker 数据库脚本的运行证据。

```text
cd backend
TEST_DATABASE_PACKAGE=./internal/database TEST_DATABASE_FIXTURE_MODE=clone bash ../scripts/test-database.sh -run TestLegacyConversionAuditMapsRowsAndReplays -count=1
ERROR: permission denied while trying to connect to the docker API
```

历史转换证据继续保留未映射文件、文件版本和上传会话的 `manual_mapping_required` 状态。删除 merchant-only 页面和客户端没有删除这些历史事实或转换审计记录。
