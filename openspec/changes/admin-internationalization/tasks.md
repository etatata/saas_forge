# Tasks

## 1. Canonical 路由与旧入口

- [x] 1.1 为 `/admin/[locale]` 路由解析、locale 允许列表、旧 `/admin/**` 308、默认语言、token、safe `returnTo`、admin host 和 API 路径边界编写失败优先测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 1.2 实现后台 locale route tree、locale helper、proxy 兼容重定向和 surface 路由校验，运行路由与 surface 测试确认通过，并为本任务创建 Git commit

## 2. 消息目录与稳定导航描述

- [x] 2.1 为两种 locale 的 Admin message catalog、导航分组、权限名称、错误 code 映射、重复参数和缺失消息回退编写失败优先测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 2.2 将 `packages/api-client` 的后台导航描述收敛为稳定 section、group、permission 和 href 标识，建立 Web 侧 typed message catalog 与 `AdminLocaleProvider`，运行消息和导航测试确认通过，并为本任务创建 Git commit

## 3. 认证与会话边界

- [x] 3.1 为 locale-aware AdminBoundary 登录跳转、safe `returnTo`、认证 token 保留、Admin audience、MFA 和 CSRF 不变编写失败优先测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 3.2 迁移 Admin 登录、激活、验证邮箱和重置密码页面到 `/admin/[locale]`，让 `AdminAuthPage`、`AuthPanel`、`AdminActivation` 和 `AdminBoundary` 使用当前 locale，运行认证组件和 Admin boundary 测试确认通过，并为本任务创建 Git commit

## 4. 后台 Shell 与通用组件

- [x] 4.1 为 AdminShell、Header、侧边栏、当前导航、step-up 对话框、加载、禁止访问、重试、空状态和通用错误的中英文渲染编写失败优先测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 4.2 接入 locale-aware AdminShell、console layout、console-kit、错误 code 映射和日期时间数字格式化，运行通用后台组件测试确认通过，并为本任务创建 Git commit

## 5. 业务控制台迁移

- [x] 5.1 迁移 users、workspaces 和 admins 控制台的标题、筛选、权限、状态、操作、详情和空错误状态，补充两种 locale 的组件测试并运行通过，为本任务创建 Git commit
- [x] 5.2 迁移 capabilities、providers、templates、design、explore-content 和 operating-parameters 控制台的消息与格式化，补充两种 locale 的组件测试并运行通过，为本任务创建 Git commit
- [x] 5.3 迁移 platform-config、credit-adjustments、orders、refunds、model-costs、ai-calls 和 tickets 控制台的消息与格式化，补充两种 locale 的组件测试并运行通过，为本任务创建 Git commit

## 6. 邮件默认语言与文档元数据

- [x] 6.1 为 Admin 验证、重置和激活邮件使用 `zh-CN` 模板与 `/admin/zh-CN/...` 链接编写失败优先的 identity 和邮件测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 6.2 更新 identity 邮件链接生成和相关测试，保持 token 单次消费、有效期、MFA 约束和 outbox 行为，运行后台身份测试确认通过，并为本任务创建 Git commit
- [x] 6.3 为后台 locale layout、page metadata、noindex、proxy locale header 和初始 HTML `lang` 编写失败优先测试，确认实现前按预期失败，并为本任务创建 Git commit
- [x] 6.4 实现后台 metadata、noindex、根布局 HTML `lang` 和后台 locale 请求头，核对 page-plan 中的 canonical 路由与源码一致，运行 metadata、proxy 和 page-plan 检查确认通过，并为本任务创建 Git commit

## 7. 集成验收

- [x] 7.1 增加 Admin host 下登录、激活、重置、验证、概览、权限过滤、动态详情、查询参数和旧 URL 重定向的中英文 smoke 验证，确认 user session 不能进入 Admin 且 Admin session 不跨 locale 丢失，为本任务创建 Git commit
- [x] 7.2 在最终工作区运行后台聚焦测试、API client 测试、前端 lint、typecheck 和 `pnpm check`，记录基线、命令、起止时间、退出状态和失败项，确认所有场景通过后为本任务创建 Git commit

## Workflow follow-up

- 在实现任务完成并完成复核后，运行 `openspec validate admin-internationalization --strict`。
- 后续如需英文验证、重置和激活邮件，创建独立变更扩展 EmailRequest、Admin 语言事实、identity/outbox 和邮件模板。

## 8. 后台页面下线

- [x] 8.1 移除模板管理和探索内容的侧栏、概览与路由入口，核验两种语言和旧地址均返回 404。

8.1 实现提交 `28abe67`。2026-11-30 使用 Chromium 通过 MFA 登录，验证中英文概览与侧栏均已移除两项入口，站点设计可正常打开。六个已下线路由均返回 404。首次工程检查发现旧 Next 路由类型声明，刷新后北京时间 17:02:54 至 17:03:05 执行 `pnpm check` 通过，Web 125/125。

- [x] 8.2 下线运营参数页面、导航和专属接口契约，验证中英文及旧地址返回 404。

8.2 实现提交 `cba7e07`。2026-11-30 从真实 MFA 登录后的中英文概览与侧栏确认入口已移除，两个语言地址与兼容地址均返回 404。北京时间 18:28:30 至 18:28:39 运行 `pnpm check` 通过，Web 123/123。最终生成文件通过 `pnpm contracts:check`，变更通过 OpenSpec 严格校验。
