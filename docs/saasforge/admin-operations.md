# SaaSForge 后台运营手册

## 操作边界

后台退款、credits 调整、失败任务重试和供应商切换都通过 Admin API 执行。每个写操作必须带后台会话、对应权限、幂等键和可追溯原因。服务端将操作者、动作、资源、原因和创建时间写入审计摘要。

## 常用流程

1. 在后台确认目标订单、workspace 或失败任务的当前状态。
2. 先完成 step-up 认证，再提交带 `reason` 与 `idempotencyKey` 的操作请求。
3. 使用返回的操作标识查询处理状态。重复提交同一幂等键返回原操作，不产生第二次副作用。
4. 对 provider 超时、退款金额不一致或 credits 已被使用的情况保留待处理状态，交由具有更高权限的管理员复核。

## 权限与审计

供应商配置需要 `provider.configure`，退款需要 `refund.approve` 或 `refund.process`，credits 调整需要 `credits.adjust`，失败任务处置需要 `jobs.retry`。内容发布仍由 `content.publish` 控制。原因为空、幂等键为空或资源不属于当前运营范围时，Admin API 拒绝请求并不写入操作记录。

