# SaaSForge E2E 主链路复验记录

## 范围

- OpenSpec 变更：`backend-architecture-convergence`
- 任务：5.4
- 记录时间：2026-11-27，Asia/Shanghai

## 结果

- 隔离 PostgreSQL 启动、迁移和清理阶段通过。
- browser lifecycle 在提升本地监听环境中 10/10 通过。
- mainline fixture 在 Go 编译阶段失败，当前入口仍导入已删除的 `internal/accesspolicy`、`application`、`assets`、`catalog`、`creation`、`media` 和 `workflow` 历史模块。
- 当前 fixture/spec 仍验证旧商家任务、视频报告、工单和旧 AI 调用 API，没有覆盖现行 SaaSForge 的邀请注册、OAuth、checkout、webhook、订阅重拉、canonical credits、AI run、文件上传、内容发布和后台处置链路。

## 证据

```text
node --test scripts/browser/lifecycle.test.mjs
PASS 10/10（提升本地监听环境）

pnpm test:browser
PostgreSQL/lifecycle PASS
Browser mainline FAIL
artifact: .local/browser-mainline/2026-11-26T20-33-02.027Z-71624
fixture error: no required module provides package saasforge.local/backend/internal/accesspolicy
```

历史失败日志保留在原 artifact。任务 5.4 需要整体迁移 fixture/spec 到当前 User/Admin API，并补齐现行场景的 browser 验收。
