## ADDED Requirements

### Requirement: Persistent admin authentication

Admin API SHALL 依照现有 OpenAPI 处理后台认证。在当前数据库上，拥有有效密码和 MFA 的已启用管理员 MUST 能创建后台会话并读取有效权限。后台身份验证 MUST 使用服务器端有效会话、独立 audience、原有来源、CSRF、限流及 step-up 规则。

#### Scenario: Admin logs in and changes the interface language

- **WHEN** 管理员从后台登录表单提交有效密码和 MFA，随后从中文页面切换到英文
- **THEN** 服务继续依据同一个后台会话展示获准的控制台资源

#### Scenario: Admin session ends

- **WHEN** 管理员注销或者其会话失效
- **THEN** Admin API 拒绝该会话读取受保护资源，User 会话不能替代它

### Requirement: Admin high-risk reauthentication

Admin API SHALL 使用仅包含 6 位 MFA 验证码的重新验证请求处理高危操作。管理员登录、激活、修改密码以及 User API 重新验证 MUST 保持现有密码语义。

#### Scenario: Admin reauthenticates with MFA code

- **WHEN** 已登录的管理员提交有效的 6 位 MFA 验证码
- **THEN** 系统在当前管理员会话上记录新鲜的重新验证状态，并允许后续高危操作在有效窗口内执行

#### Scenario: Admin reauthentication rejects an invalid code

- **WHEN** 管理员重新验证请求缺少有效的 6 位 MFA 验证码
- **THEN** 系统拒绝请求且不更新会话新鲜度

### Requirement: Admin account recovery

Admin API SHALL 接入既有后台邮箱验证、密码重置、激活和重新验证契约。限时挑战、单次消费、MFA 绑定和加密投递信封 MUST 使用原有领域规则。

#### Scenario: Admin consumes an activation challenge

- **WHEN** 获邀管理员通过有效链接绑定 MFA 并完成激活
- **THEN** 身份事务启用账户并消费挑战，后续登录需要密码和 MFA

#### Scenario: Local operator provisions a new full-permission admin
- **WHEN** 运维人员在本地运行全权限开户命令并使用新邮箱
- **THEN** 系统按当前后台权限目录开户并保留邮箱验证和 MFA 登记流程，密码与登记信息写入私有文件；已有邮箱再次执行时提示冲突
