# Design

## Context

本变更的动机和范围见 `proposal.md`，可观察行为见 `specs/admin/internationalization/spec.md`。

当前后台位于独立 Admin host 的 `/admin/**` 路由下。认证路由组和控制台路由组分开，控制台由客户端 `AdminBoundary` 和 `AdminShell` 包裹。Admin API、CSRF、MFA、step-up 和会话 audience 已经与用户端分离。后台组件与 `packages/api-client/src/admin-console.ts` 中仍有大量中文展示文案和 `/admin` 固定路径。根 layout 的 HTML `lang` 固定为 `zh-CN`，后台邮件由 identity 服务固定生成 `/admin/...` 链接。

## Goals / Non-Goals

**Goals:**

- 建立 `/admin/[locale]/...` canonical 后台路由并覆盖认证页、控制台、动态详情页和查询页。
- 保留 admin host、Admin API 路径、独立 Admin session、权限、CSRF、MFA、step-up 和审计边界。
- 为后台建立可测试的 typed message catalog、locale provider 和格式化入口。
- 让旧 `/admin/**` 链接安全迁移到默认语言 canonical URL。
- 让初始 HTML、metadata 和可见格式使用当前后台 locale。
- 为现有后台页面建立准确的 page-plan 映射。

**Non-Goals:**

- 不使用 `/{locale}/admin/**`，不把后台路由放入用户端 `[locale]` layout。
- 不修改 `/api/v1/admin/**`、Admin session Cookie、权限模型或数据库表。
- 不在本变更中加入 Admin 用户语言偏好、Cookie 持久化或 workspace 级语言设置。
- 不在本变更中改造 Admin 验证、重置和激活邮件的语言模板或 OpenAPI EmailRequest。
- 不让后台页面进入公开 sitemap 或用户端导航。

## Decisions

### Canonical route topology

在 `app/admin/[locale]` 下重建 auth 和 console route groups。父级 `app/admin/layout.tsx` 保留后台 metadata 和 host 边界，locale layout 负责校验 locale、生成默认 metadata、设置 noindex 约束并向子树提供 locale。

选择 `/admin/[locale]` 是因为它保留现有 admin host 和 `/admin` 命名空间。`/{locale}/admin` 会与用户端 `[locale]` layout 共享路由边界，容易把 user 导航、session 和后台权限混在一起。Cookie 或请求头方案无法让深层链接独立表达语言，也会使页面 metadata 和认证链接依赖隐式状态。

### Legacy redirect boundary

proxy 根据 admin host 和 `/admin` 前缀识别旧入口。无 locale 的页面请求返回 308 到 `/admin/zh-CN` 对应路径。重定向只复制认证流程允许的 `token`、`returnTo` 和当前页面查询参数，`returnTo` 必须是同源绝对路径并拒绝 `//` 或外部 origin。根 `/` 继续进入后台入口，再由默认语言重定向统一到 `/admin/zh-CN`。

API `/api/v1/admin/**` 不参与页面 locale 重定向。这样后端路由、CSRF 来源检查和 API client 不需要引入页面语言段。

### Locale context and message catalog

新增 typed `AdminMessages` 和 `AdminLocaleProvider`。服务端认证页通过 locale 解析消息和 metadata，客户端 console layout 将 locale、消息目录和格式化函数放入 Provider。`AdminShell`、`AdminBoundary`、`AdminAuthPage` 和业务 console 从 Provider 读取展示文案。

`packages/api-client/src/admin-console.ts` 只保留稳定的 section ID、group ID、href 和 permission。导航名称、权限名称和状态文本由 `apps/web` 的消息目录按 locale 映射。API transport 继续抛出稳定错误 code，`apps/web` 根据 code 和 locale 生成可见错误文本。

消息目录按 auth、shell、navigation、common、error 及业务域拆分。这样业务 console 可以逐域迁移，也避免所有后台组件共享一个无结构的字符串对象。

### Session, return path and token handling

`AdminSessionBoundary` 接收 locale-aware login path。未认证时把当前安全后台路径编码到 `returnTo`，登录成功后返回目标路径。激活、验证邮箱和密码重置页面继续从当前 locale URL 读取一次性 token，token 只在页面跳转时按 URL 编码保留。

语言切换只修改 `/admin/{locale}` 段，不改变 Admin session Cookie、API audience、CSRF token、MFA 状态、权限集合或 workspace/resource ID。高风险操作仍通过既有 step-up 和审计路径完成。

### HTML language and metadata

共享 locale 路径解析逻辑同时支持用户端的首段 locale 和后台的第二段 locale。proxy 根据 pathname 注入可信的 locale 请求头，根 layout 使用该值设置服务端 `<html lang>`。Admin locale layout 生成当前语言的后台默认标题、description 和 noindex metadata，页面级标题从同一消息目录读取。

客户端 effect 只能在 hydration 后修正文档语言，首屏仍会暴露固定的 `zh-CN`。请求头方案与现有 nonce 转发路径一致，能让服务端 HTML 和辅助技术从首屏获得正确语言。

### Transactional email boundary

本变更保持后台邮件默认中文。identity service 继续生成 `/admin/zh-CN/...` 链接，避免在没有 Admin locale 事实、邮件 outbox snapshot 和模板版本的情况下把页面 URL 语言误当成邮件语言。

如果后续启用后台英文邮件，需要单独扩展 OpenAPI EmailRequest、Admin provision/resend 的 locale 输入、Admin 账号语言事实、identity/outbox、邮件模板和生成客户端。本变更不预留隐式字段或兼容分支。

## Risks / Trade-offs

- [Risk] 新 route tree 与旧链接并存时会形成两套可访问 URL → 通过 proxy 308、canonical metadata 和测试确保旧路径只作为兼容入口。
- [Risk] 全量后台文案迁移容易遗漏业务组件 → 按 auth/shell、console-kit、导航和业务域拆分消息命名空间，并为每个页面组补充两种 locale 的渲染测试。
- [Risk] 把 label 留在 api-client 会让 transport 包依赖展示语言 → 只保留稳定 ID，在 Web 层映射 locale 文案，并保留现有权限过滤结果。
- [Risk] AdminBoundary 的客户端重定向丢失原始页面 → 将 locale-aware login path 与安全 `returnTo` 作为 Boundary 输入，并覆盖未登录深层页面测试。
- [Risk] `/admin/en-US` 页面仍声明中文 HTML → proxy、root layout 和 admin locale layout 共用同一 locale 解析测试，验证初始 HTML 的 `lang`。
- [Risk] 默认中文邮件链接与英文后台页面存在语言差异 → 在 spec 中固定当前阶段邮件行为，后续邮件本地化使用独立变更处理。
- [Risk] 现有 page-plan 路径与代码不一致 → 新变更 page-plan 以当前 `apps/web/app/admin` 源码为准，实施前完成旧路径核对。

## Migration Plan

1. 先补 locale 路由、legacy redirect、query/token 安全处理和 Admin session redirect 的失败优先测试。
2. 建立 `/admin/[locale]` route tree、locale layout、后台语言切换入口和 metadata/noindex。
3. 抽取稳定导航与权限 ID，加入 typed message catalog、AdminLocaleProvider 和 locale-aware formatter。
4. 迁移 AdminAuthPage、AdminBoundary、AdminShell、console-kit 和认证错误映射。
5. 按页面域迁移 users、workspaces、catalog、content、billing、monitoring、support 和 settings console 文案。
6. 扩展 proxy、surface 和根 layout 测试，验证 admin host、API 路径、HTML `lang`、session audience 和旧 URL 兼容。
7. 运行后台聚焦测试、前端 lint/typecheck、页面 smoke 和完整工程门禁，记录验证证据后按任务分别提交 Git commit。

回滚时先恢复旧 `/admin/**` 页面入口和固定中文消息，再移除 locale route tree 与 legacy redirect。Admin API、Admin session 和数据库不需要回滚。
