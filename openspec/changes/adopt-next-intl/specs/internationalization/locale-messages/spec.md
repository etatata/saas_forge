# Spec Delta

## Purpose

为用户端、公开站点和后台提供统一的 locale 消息与区域格式化能力，使首屏、客户端交互、认证流程和后台页面在 `zh-CN` 与 `en-US` 下保持一致。

## ADDED Requirements

### Requirement: Locale message resolution

公开页面、用户端页面和后台页面 MUST 根据当前 URL locale 加载对应语言资源。支持的 locale MUST 为 `zh-CN` 和 `en-US`。

#### Scenario: Render an English user page
- **WHEN** 用户访问 `/en-US` 下的公开页面或用户页面
- **THEN** 页面可见固定文案、页面标题和辅助文本使用英文资源

#### Scenario: Render the English personal account page
- **WHEN** 用户访问 `/en-US/app/account`
- **THEN** 个人账号页的标题、资料表单、安全操作、异步反馈、错误提示和辅助文本使用英文资源

#### Scenario: Render an English admin page
- **WHEN** 管理员访问 `/admin/en-US` 下的后台页面
- **THEN** 页面可见固定文案和 HTML `lang` 使用英文资源

#### Scenario: Reject an unsupported locale
- **WHEN** 请求包含未启用的 locale
- **THEN** 系统返回可识别的路由错误或受控回退，并且不加载任意未验证的资源

### Requirement: Server and client message access

固定界面文案 MUST 能够在 Server Component 和 Client Component 中按 namespace 读取。API transport、业务数据层和用户生成内容 MUST 使用稳定 code 或原始数据，由页面边界负责本地化展示。

#### Scenario: Translate a server-rendered message
- **WHEN** Server Component 使用当前 locale 渲染固定文案
- **THEN** 首屏 HTML 包含当前 locale 的文案

#### Scenario: Translate a client interaction
- **WHEN** Client Component 在表单提交或异步操作后显示固定状态
- **THEN** 状态文案使用当前 locale，且不需要重新实现 locale 解析

#### Scenario: Translate an API error code
- **WHEN** API 返回稳定错误 code
- **THEN** 页面根据当前 locale 显示对应的错误文案，并保留原始 code 供日志和测试使用

### Requirement: Regional formatting

页面 MUST 根据当前 locale 格式化日期、时间、数字、货币和复数。格式化 MUST 使用服务器或 API 提供的事实数据，不得改变金额、数量或时间戳的业务含义。

#### Scenario: Display a localized amount
- **WHEN** 用户查看带币种的价格或账单金额
- **THEN** 页面按当前 locale 和原始币种展示格式化金额

#### Scenario: Display pluralized text
- **WHEN** 页面显示数量相关的固定文案
- **THEN** 页面使用当前 locale 的复数规则和数量值生成文案

### Requirement: URL and navigation compatibility

用户端 MUST 保持 `/{locale}/...` 的 locale 前缀。后台 MUST 保持 `/admin/{locale}/...` 的路径结构。语言切换 MUST 保留允许的页面路径、筛选参数和安全 `returnTo`，并继续拒绝外部跳转参数。

#### Scenario: Preserve a user deep link
- **WHEN** 用户从 `/zh-CN/app/workspaces/{workspaceId}/ai` 切换到英文
- **THEN** 系统导航到对应的 `/en-US/app/workspaces/{workspaceId}/ai`，并保留允许的查询参数

#### Scenario: Switch the personal account page language
- **WHEN** 用户在 `/en-US/app/account` 的语言下拉选择简体中文
- **THEN** 系统导航到 `/zh-CN/app/account`，保留当前用户会话、页面路径和允许的查询参数
- **AND** 语言切换不调用 profile 更新接口，也不改变昵称、头像或现有 `uiLocale` 后端字段

#### Scenario: Preserve an admin deep link
- **WHEN** 管理员从 `/admin/zh-CN/workspaces` 切换到英文
- **THEN** 系统导航到 `/admin/en-US/workspaces`，并保持 Admin session、权限和资源标识不变

#### Scenario: Reject an unsafe return path
- **WHEN** 语言切换或认证回跳携带外部 origin、协议相对路径或未允许的参数
- **THEN** 系统拒绝该目标并使用安全的 locale 入口

### Requirement: Message catalog completeness

用户端和后台发布构建 MUST 验证 `zh-CN` 与 `en-US` 的必需 namespace 和 message key 结构一致。缺失的必需翻译 MUST 在测试或构建阶段可识别。

#### Scenario: Detect a missing required key
- **WHEN** 某语言缺少已登记的必需 message key
- **THEN** 对应的 locale 检查失败并指出缺失 namespace 或 key

#### Scenario: Render a complete locale catalog
- **WHEN** 两种语言都包含必需 message key
- **THEN** 用户端和后台的 locale 测试可以在两种语言下完成渲染
