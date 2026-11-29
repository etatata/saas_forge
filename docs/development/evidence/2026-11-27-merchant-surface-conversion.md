# Merchant Surface 数据转换核对

> historical-only

## 核对范围

- 历史转换迁移：`backend/migrations-saasforge/0010_legacy_to_canonical.sql`
- 媒体与 AI 快照：`backend/migrations-saasforge/0013_legacy_media_ai_snapshot.sql`
- 转换审计：`backend/migrations-saasforge/0014_legacy_conversion_audit.sql`
- 数据库测试：`backend/internal/database/legacy_conversion_test.go`

## 现有证据

`0014` 为每个历史源表记录源行数、转换行数、未解析行数、source checksum 和状态，并把无法转换的原始行写入 `legacy_conversion_issues`。文件、文件版本和上传会话当前保留 `manual_mapping_required` 问题，状态为 `partial`，不能在页面下线时静默删除。

`0010` 和 `0013` 保留删除前快照。转换使用幂等键进行前向写入，运行时不启用 legacy 与 canonical 双写。

## 迁移结论

用户、空间成员和旧 AI 运行已有 canonical 转换入口。旧资产和作品页面可以先下线，历史文件对象需要继续保留到人工映射和保留策略完成。

## 验证入口

```text
go test ./internal/database -run LegacyConversion -count=1
```

本 worktree 当前命令因 `backend/go.mod` 使用 `dianying.local/backend`，而测试导入 `saasforge.local/backend/migrations-saasforge` 失败。该失败保留为当前基线证据，待后端模块路径收敛后复验。

本记录保留原有转换限制，不把 `partial` 记录改写为通过。
