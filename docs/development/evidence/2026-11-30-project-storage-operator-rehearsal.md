# 项目文件整体切换本地运维演练

2026-11-30 12:26–12:27 CST，在临时 PostgreSQL 17.5 和两个独立的回环 HTTP 对象服务上执行运维指南。配置中心使用实际查询、加密候选配置、私有探测、维护锁、复制确认、发布及回退。对象请求使用项目 AWS SDK 和真实 HTTP，文件存放在两个不同的临时目录。云端 IAM、CDN 及公网链路留给 4.2 验证。[运维指南](../platform-configuration.md) · [本机桶实现](../../../backend/internal/testutil/browser_object_store.go)

运行时包含切换事务 `a32a197`、对象服务 `1673248`、三家原生下载签名 `e94d0e9`，以及本次提交的本机桶前缀和访问控制夹具。后台配置和浏览器各有独立验收记录，本演练通过配置中心方法和 SDK 运行，使用合成小样本核对字节与引用。

| 阶段 | 操作与结果 |
| --- | --- |
| 备份和前缀 | 源为 `operator-source/old/project/`，目标为 `operator-target/new/`。导出 `storage_objects` 清单，`pg_dump -Fc` 备份临时 schema，`pg_restore --exit-on-error` 写入独立恢复库。两库三个原文件的 ID、归属、版本、相对键、大小、摘要逐项相同。三个对象的备份放入业务桶外独立目录。 |
| 正向切换 | 在旧配置 revision 1 准备并探测 revision 2，开启维护。从外部操作员进程对三个文件逐个 GET、校验整件 SHA-256、按新前缀条件 PUT，再 GET 核对目标。三个对象合计 88 字节。完成最终核对后确认并发布。 |
| 撤权与缺件 | 发布后在目标注入一个已登记对象缺失。源桶撤权验证请求返回 403。随后重新计数，通过配置中心受理的操作成功读取其他两个文件，读取缺件得到 `port.ErrMissing`。操作员从独立备份取回该件，用登记的 SHA-256 和长度确认，按原逻辑键补入目标。再次读取原引用得到原字节。 |
| 新增与删除 | 在 revision 2 通过项目操作写入一个新对象，删除原附件并写入删除时间。源桶自撤权验证之后收到的请求总数为 **0**，包含补件期间。 |
| 逆向切换 | 恢复原桶候选访问，重新探测、开启维护，外部操作员重导四条记录（三个有效、一条已删），反向复制新增文件，回读三个有效对象并核对摘要，按确认的删除清单移除原桶对应键。确认并回退，新生效版本为 revision 3。 |
| 收尾 | 对退出服务的目标桶撤权并用独立请求确认 403。之后应用在 revision 3 从原桶读回三个有效对象，已删对象返回缺件；退出服务的桶收到的请求总数为 **0**。独立恢复库仍保有切换前的三条记录，当前库保有四个原始文件 ID/引用及对应状态。 |

本次使用临时 Go overlay 搭建四个等待操作员的阶段。第二个进程逐阶段执行 `forward`、`repair`、`reverse`、`final`，每阶段成功后才放行下一次维护动作。复制使用 SDK 生成的短期回环授权，测试凭据、授权 URL 和临时对象均未写入记录。首轮启动时并行变更中的平台配置测试引用尚未实现的 `WithProjectUpload`，编译退出 1。随后在独立测试包加载相同的真实配置中心实现和数据库迁移。

| 检查 | 结果 |
| --- | --- |
| `go test -overlay="$OPERATOR_WORKDIR/overlay.json" ./internal/testutil -run '^TestInteractiveOperatorRehearsal$' -count=1 -v` | 退出 0，用例 69.41 秒，包 69.948 秒。 |
| 四次独立操作员命令 | 全部退出 0。数据库备份先恢复后比较，正反向所有复制对象均回读；两次撤权后应用对退出桶的请求各 0 次。 |
| `go test ./internal/testutil ./internal/filevault/storage -run '^(TestOperatorBucketPrefixes\|TestBrowserObjectStoreWire\|TestProjectSDKProtocol)$' -count=1` | `testutil` 2.010 秒、`storage` 0.501 秒，退出 0。含独立物理前缀、撤权拒绝、CORS、Range、ETag、分片、签名过期和三家协议签名。 |

恢复库和对象备份分别位于独立的本机数据库与目录。数据库备份运行时另由 `TestProjectStorageOnlyProductionProcesses` 检查生产启动与单独备份依赖。本次没有连接实际 R2 备份桶，也没有启用公有云服务。
