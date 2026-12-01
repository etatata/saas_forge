# Tasks

## 1. 路由盘点与失败测试

- [x] 1.1 盘点 `app/admin/**`、`adminLocalePath`、Admin metadata、认证回跳、邮件链接、OAuth 配置和测试 fixture，输出旧路径引用清单并用 `rg` 验证范围，提交该任务独立 Git commit。
- [x] 1.2 先为 locale-first Admin 路由、旧路径 308、User/Admin Host 边界、API 绕过、`returnTo` 规范化和 metadata canonical 编写失败测试，运行相关前端测试确认按预期失败，提交该任务独立 Git commit。
- [x] 1.3 确认 `adopt-next-intl` 已提供可复用的 routing、navigation 和 Provider，运行依赖版本、类型检查和最小构建验证本变更的前置条件，提交该任务独立 Git commit。

## 2. Route Tree 与布局边界

- [x] 2.1 创建 `app/[locale]/(public)`、`app/[locale]/(user)` 和 `app/[locale]/(admin)/admin` route groups，验证公开、用户和后台页面的 URL 与预期一致，提交该任务独立 Git commit。
- [x] 2.2 将用户 session、workspace Provider、用户 Header 和用户导航下移到 `(user)/layout.tsx`，验证 Admin 页面不再读取 User session 或 workspace 上下文，提交该任务独立 Git commit。
- [x] 2.3 将 Admin auth、console、Admin session、权限边界、AdminShell 和 noindex layout 迁移到 locale-first route tree，验证认证页、控制台列表和详情页在两种 locale 下可渲染，提交该任务独立 Git commit。
- [x] 2.4 更新 locale layout 的 `generateStaticParams`、HTML `lang`、metadata 和 Provider 边界，运行用户与后台 layout 测试验证首屏语言和上下文隔离，提交该任务独立 Git commit。

## 3. Proxy、Surface 与旧 URL 迁移

- [x] 3.1 更新 `surface.ts` 和 `proxy.ts` 识别 `/{locale}/admin/**`，保持 User Host、Admin Host、User API、Admin API、静态资源和 CSP 行为，运行 surface 与 Proxy 测试验证跨 surface 请求被拒绝，提交该任务独立 Git commit。
- [x] 3.2 实现 `/admin/{locale}/...`、无 locale `/admin/...` 和 Admin Host 根入口到 locale-first canonical URL 的 308 重定向，验证默认 locale、状态码、查询参数和循环重定向测试通过，提交该任务独立 Git commit。
- [x] 3.3 迁移 `returnTo` 和查询参数规范化，保留允许的 token、筛选参数和同源路径，拒绝外部 origin、协议相对路径和未允许认证参数，运行安全回归测试，提交该任务独立 Git commit。
- [x] 3.4 删除旧 Admin route tree 被调用前的渲染入口，验证旧路径只能返回 308，API 路径不会进入页面 locale 重定向，提交该任务独立 Git commit。

## 4. 导航、认证、邮件与 SEO

- [x] 4.1 将 AdminShell、AdminBoundary、AdminAuthPage、Admin language switcher 和业务组件中的后台链接改为 `/{locale}/admin/...`，运行导航、权限过滤和深链接测试，提交该任务独立 Git commit。
- [x] 4.2 更新登录、激活、验证邮箱、重置密码、step-up、邮件模板链接、OAuth redirect URI 和回调白名单，运行 token、state、code、sessionStorage 和真实登录测试，提交该任务独立 Git commit。
- [x] 4.3 更新 Admin metadata、canonical、hreflang、noindex、sitemap 排除和 revalidation 路径，运行 metadata、缓存和公开索引测试，提交该任务独立 Git commit。
- [x] 4.4 核对并更新适用 page-plan、路由引用和验证证据，运行链接检查和页面映射检查，提交该任务独立 Git commit。

## 5. 切换、清理与集成验收

- [ ] 5.1 在兼容窗口中运行用户端、后台、API、旧 URL 308、locale 切换、认证回跳和 Host 隔离 smoke，确认新路径成为唯一页面 canonical，提交该任务独立 Git commit。
- [ ] 5.2 更新所有内部链接、测试 fixture 和部署配置后删除旧 `app/admin/**` 页面、旧 locale 解析和重复路径辅助函数，运行 `rg` 和类型检查确认无残留引用，提交该任务独立 Git commit。
- [ ] 5.3 使用真实登录流程验收 `/zh-CN/admin`、`/en-US/admin`、后台深层页面和旧 `/admin/{locale}` 地址，确认 Admin session、权限、CSRF、MFA、step-up、资源 ID 和 returnTo 均保持正确，保存验证证据并提交该任务独立 Git commit。
- [ ] 5.4 在稳定最终基线上运行 `pnpm check`、OpenSpec 严格校验、前端构建和适用的缓存回归检查，确认失败项已关闭并记录命令、基线、环境和结果，提交该任务独立 Git commit。

## Workflow follow-up

- 代码实现完成并通过项目门禁后，按仓库规则确认每个任务都有独立 Git commit。
- 迁移和验收完成后运行 `$openspec-archive-change` 归档本变更，并保留旧 URL 迁移和真实登录证据。
