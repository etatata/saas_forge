# 平台配置中心

平台运行配置按 `storage`、`mail`、`oauth` 和 `platform` namespace 管理。数据库连接、根加密密钥、会话签名密钥、服务地址和前端 Origin 属于启动引导配置，继续从环境或 Secret Manager 读取。

服务启动时先读取启动引导配置，再加载数据库中的已发布 namespace 版本。数据库没有版本时，旧环境变量可以通过一次性的 `environment-import` 生成初始版本。已存在已发布版本后，环境变量不会覆盖数据库配置。

后台修改配置时先保存草稿，再执行 provider probe，探测通过后使用 expected revision 和幂等键发布。凭据只接受写入，读取、审计和日志显示脱敏标识。凭据轮换应创建新的 secret reference 并发布新版本，旧版本保留用于审计和受控回退。

探测失败只保留草稿和失败摘要，当前版本与存储路由继续有效。运行时刷新失败时进程继续使用上一份有效快照，readiness 应显示 namespace 当前 revision 与目标 revision 的差异。
