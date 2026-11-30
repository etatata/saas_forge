# OpenSpec

## Planning Entry

本仓库 V1.1 规划入口为 [establish-saasforge-template](changes/establish-saasforge-template/proposal.md)，来源为用户指定的产品需求与技术方案。规划文件不表示功能实现、验收通过或环境启用；主规范同步及归档按根 [AGENTS.md](../AGENTS.md) 另行执行。

| 入口 | 用途 |
| --- | --- |
| [proposal.md](changes/establish-saasforge-template/proposal.md) | 动机、阶段范围与能力清单 |
| [specs](changes/establish-saasforge-template/specs/) | 各能力目标行为、权限与验收场景 |
| [design.md](changes/establish-saasforge-template/design.md) | 架构、事务、数据边界及阶段签认决策 |
| [page-plan.md](changes/establish-saasforge-template/page-plan.md) | 页面归属、路由及具体 UI 图映射 |
| [tasks.md](changes/establish-saasforge-template/tasks.md) | 唯一实施任务清单与完成状态 |
| [traceability.md](changes/establish-saasforge-template/traceability.md) | 来源基线、AC/T 覆盖及证据定位 |

V1.1 业务功能完成后，第 10、12 组的剩余工作按[下一版本运营监控、观测与恢复清单](backlog/next-version-operations/tasks.md)实施。

业务文件存储的后续规划见[项目整体切换技术方案](changes/switch-project-file-storage/design.md)和[行为规范](changes/switch-project-file-storage/specs/storage-backends/spec.md)。该变更接替配置中心中按历史物理位置访问业务文件的设计，实施进度见[任务清单](changes/switch-project-file-storage/tasks.md)。

## Inspection

CLI 安装、版本及切换 Node 后的命令排障见[本地开发指南](../docs/development/local-development.md#openspec-cli)。

在仓库根目录执行：

```sh
openspec status --change establish-saasforge-template
openspec validate establish-saasforge-template --strict
```

status 的规划完成标记只检查产物存在；实现进度以 tasks 的逐项状态及其证据核对。`openspec/specs/` 在同步前仍保留原状，查看本次目标行为请进入活动变更的 specs。
