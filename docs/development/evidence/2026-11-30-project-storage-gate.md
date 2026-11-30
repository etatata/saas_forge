# 项目文件存储本地工程门禁

2026-11-30，macOS arm64、Node 24.15.0、pnpm 10.33.0、Go 1.25.5、OpenSpec 2.2.0。项目方限定本地验收。数据库集成使用临时 PostgreSQL 17，浏览器和 SDK 协议测试使用回环 HTTP 对象服务。

## 工程和范围

所有门禁时间使用 UTC。最终源码为 `6f5be42`。工作区另有 AGENTS.md、设计素材和独立主题变更，均未纳入该批次提交。

| 基线与命令 | 时间 | 退出与结果 |
| --- | --- | --- |
| `a76cf88` 的 `pnpm check` | 05:13:31–05:13:32 | 1，运行时依赖检查发现 workspace 历史仓储。移动成员写权限查询到现行 `workspace/repository` 后，聚焦运行时检查通过。 |
| `d5c3741` 的 `pnpm check` | 05:17:21–05:17:22 | 1，用户领域清理脚本把附件播放的标准媒体类型和原生标签判为已移除的制作产品。增加标准 MIME、DOM 和 ffprobe 的限定上下文，保留对产品路径和能力名的拒绝。正反例 7/7，仓库扫描通过。 |
| `6f5be42` 的 `pnpm check` | 05:22:00–05:22:16 | **0**，15.98 秒，输出 `Checks passed`。前后端类型检查、Go 门禁包、根 OpenAPI 校验、生成类型新鲜度通过。Web 124/124 通过，跳过 0。 |
| `openspec validate switch-project-file-storage --strict`、`git diff --check b81bda5..6f5be42` | 05:22 | 两项均为 0。独立的 `pnpm contracts:bundle:check` 在 05:13 退出 0，之后的仓储、附件守卫和夹具修改未涉及契约或生成物。 |

OpenAPI lint 保留两项提示。上传会话详情与文件授权的路由模板在静态分析中可能重叠，另有既有健康探针未声明 4XX。已执行的正常路由请求分别通过真实浏览器验收。

## 独立架构检查

在变更前提交 `b81bda5` 的独立 Git 快照和集成后的源码上运行同一组检查，对照时消除源码根路径及输出顺序差异。

| 检查 | 变更前 | 集成后 |
| --- | --- | --- |
| `bash scripts/check-domain-imports.sh` | 退出 1，31 项不同诊断 | 退出 1，23 项不同诊断，均能在基线找到，减少 8 项。 |
| `bash scripts/check-domain-types.sh` | 退出 1，6 项 SQL 类型暴露诊断 | 退出 0，无诊断。 |
| `bash scripts/test-domain-imports.sh` | 退出 1，旧用例接受了跨领域 `assets:explore_actions` 写入 | 退出 1，与基线相同的断言与输出。 |
| `go test ./cmd/check-domain-imports -count=1`（backend） | 增加新 CLI 用例后，五种设计允许的依赖被拒 | `af69327`、`668459e`、`d5c3741` 精确登记接口与装配，CLI 用例全部通过。涵盖三个新表的合法和越界写、HTTP 对公共契约的依赖、配置存储对文件端口的依赖、阻止加载实际云适配器及 handler 构造配置仓储。 |

首次集成复审检出了该批次新增的持久化依赖、HTTP 依赖及领域暴露 SQL 类型。完成适配器拆分并再次对照后，两项扫描均无新增诊断。历史守卫脚本独立于根门禁。[持久化装配](../../../backend/internal/platformruntime/project_files.go) · [CLI 场景](../../../backend/cmd/check-domain-imports/storage_boundary_test.go)

## 本地场景与公有云状态

- `a76cf88` 的临时 PostgreSQL 17.5 数据库专项在 05:12:04–05:12:28 UTC 完成，`go test -tags=integration -p 1 ./internal/platformconfig/store ./internal/testutil/projectfiles -count=1 -v` 两个完整包分别 2.471 和 18.172 秒，通过且没有跳过。六个有向切换全部验证两次撤权后的退役桶请求增量为零。后续改动沿用同一授权查询、文件逻辑与云适配器。[六向切换与凭据回归](2026-11-30-project-storage-cutover-matrix.md)

- 在双实例且每个业务池仅允许一个连接的 PostgreSQL 用例中，上传锁最初等待超时，独立有界锁池修复后，`TestProjectLockLeavesBusinessPoolAvailable` 通过（0.04 秒），并确认跨实例互斥和锁释放。三家适配器收到过期或错误的分片回执时，原有实现均误报服务暂不可用，修复后 SDK 正确识别无效回执，Worker 进入拒绝清理路径，服务端暂时不可用仍保留重试。[文件与供应商专项](2026-11-30-project-files-focused.md)
- 真实浏览器从用户及管理员登录入口完成带文件名下载、图片显示、33 MiB 视频跨域分片上传和 Range 播放，以及 MFA 后台的双语维护、发布和回退，联合用时 114.122 秒，退出 0。[浏览器记录](2026-11-30-project-storage-browser.md)
- 操作员从独立进程对原相对键执行正向及逆向复制，核对大小、SHA-256、删除清单，并从独立备份补件。两次撤权后退役桶收到的应用请求各为零。独立 PostgreSQL 备份已在临时恢复库验证。[运维演练](2026-11-30-project-storage-operator-rehearsal.md)
- AWS S3、Cloudflare R2 和阿里云 OSS 分别通过本地真实 SDK 协议及独立运行时装配测试。三家专用云桶、真实 IAM 撤权、生产 CORS 和云端复制尚未执行，OpenSpec 4.2 保持待验收。这些记录只证明所列的本地执行条件。
