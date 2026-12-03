# SaaSForge 后台运营手册

## 后台登录与邮件

Admin API 与 Worker 使用同一个 `ADMIN_AUTH_KEY`。首次配置时，在密钥管理器生成 32 字节随机值并编码为标准 Base64，保留它以便重启后继续读取 MFA 登记和待投递邮件。将 `ADMIN_ORIGIN` 与 `USER_ORIGIN` 设置为两个不同主机的完整站点来源。开发环境默认使用 `http://admin.localhost:3000` 与 `http://localhost:3000`。生产环境使用 HTTPS。

运行版本化迁移后启动 Admin API、Worker 和 Web。配置投递时，Admin API 与 Worker 均需能够解析同一套邮件配置，SMTP 使用 `SMTP_ADDR` 与 `SMTP_FROM`。Worker 从后台身份队列领取加密信封，发送账户验证、激活和重置邮件。

在仓库根目录执行以下命令，可按当前后台权限清单创建本地全权限管理员。默认邮箱为 `full-admin@saasforge.test`，也可以在命令末尾传入新邮箱。

```sh
pnpm admin:create-full
```

命令读取 `deploy/.env.local`，将随机密码与 MFA 登记文件保存到 `.local/` 下独立的私有目录，并打印文件路径。使用原有验证邮件完成邮箱验证，再将登记 URI 导入验证器。重复开户会报告邮箱已存在。

需要指定部分权限时，从 `backend` 目录执行以下命令。为该进程提供 `DATABASE_URL`、同一组后台认证与邮件配置、可审计的 `ADMIN_OPERATOR_REF`，以及待开通的 `ADMIN_PROVISION_EMAIL` 和 `ADMIN_PROVISION_PASSWORD`。

```sh
go run ./cmd/saasforge-admin-provision -permissions user.read -enrollment-file /private/path/admin-enrollment
```

`-permissions` 只列出此账号应获得的权限。将文件路径换成受控目录内的新路径。命令将验证器登记 URI 写入权限为 `0600` 的新文件。操作者将它导入验证器并通过验证邮件完成账号开通。数据库提交回执不明确时，保留该文件并先核对账户状态。

从迁移 0024 升级且尚未登记 MFA 的已启用账号，运维人员设置原 `ADMIN_PROVISION_EMAIL` 和 `ADMIN_OPERATOR_REF` 后运行 `go run ./cmd/saasforge-admin-provision invite-legacy`。系统向原邮箱发送激活链接，保留账号 ID 与权限。已完成 MFA 登记的账号继续使用原验证器。

管理员从后台登录页输入密码和验证器中的当前验证码。验证邮件默认进入中文页面，可在页面上切换语言继续。管理员切换中英文时使用同一个后台会话。变更密码、注销或停用账号后，服务端按身份规则重新验证现有会话。

## 操作边界

后台退款、credits 调整、失败任务重试和供应商切换都通过 Admin API 执行。每个写操作必须带后台会话、对应权限、幂等键和可追溯原因。服务端将操作者、动作、资源、原因和创建时间写入审计摘要。

## 常用流程

1. 在后台确认目标订单、workspace 或失败任务的当前状态。
2. 对高危写操作输入 6 位 MFA 验证码完成 step-up，再提交带 `reason` 与 `idempotencyKey` 的操作请求。博客和产品文档直接发布沿用后台会话与权限检查，不触发 step-up。内容归档和撤回仍需要 step-up。
3. 使用返回的操作标识查询处理状态。重复提交同一幂等键返回原操作，不产生第二次副作用。
4. 对 provider 超时、退款金额不一致或 credits 已被使用的情况保留待处理状态，交由具有更高权限的管理员复核。

## 权限与审计

供应商配置需要 `provider.configure`，退款需要 `refund.approve` 或 `refund.process`，credits 调整需要 `credits.adjust`，失败任务处置需要 `jobs.retry`。订阅对账使用 `finance.configure` 并要求近期重新验证。内容发布仍由 `content.publish` 控制，直接发布不要求近期重新验证，归档和撤回需要近期的管理员 MFA 验证。原因为空、幂等键为空或资源不属于当前运营范围时，Admin API 拒绝请求并不写入操作记录。

