# Tasks

执行约束：每个任务完成后必须创建一个只包含该任务改动的 Git commit，再勾选任务。测试、契约生成和完整工程门禁按仓库规则交由子 agent 执行，主 agent 在标记任务前核对其结果。

## 1. 构建期设计系统基线

- [x] 1.1 固定当前 `base-nova`、`neutral`、字体和图标配置，使用 shadcn preset 的 `theme,font` 局部应用更新 `apps/web/components.json`、`apps/web/app/globals.css` 和字体入口，核对组件 API、CSS token diff 与回滚点，并通过 `pnpm web:typecheck`。
- [x] 1.2 建立前端 `ThemeKey` 注册表、完整 semantic token schema 和默认主题，覆盖 light/dark、radius、font、chart、sidebar、focus 与 reduced-motion 元数据，并通过主题注册表单元测试。
- [x] 1.3 扩展 `apps/web/components/theme-provider.tsx` 和根布局，使服务端写入已解析的 `data-theme`，`next-themes` 继续管理 class 外观，验证 SSR 初始主题、客户端 hydration 和未知 key 默认回退测试通过。
- [x] 1.4 增加主题 token 的对比度、焦点可见性、禁用状态和 reduced-motion 校验，覆盖主题发布前的失败场景，并通过无障碍专项测试。

## 2. Landing template registry 与公开首页

- [x] 2.1 建立带稳定 key、版本、locale 能力和 SEO 声明的静态 landing template registry，接入 `apps/web/app/[locale]/page.tsx`，验证未知 key、未登记入口和 locale 不支持时回退默认模板。
- [x] 2.2 让 `generateMetadata`、公开首页 prerender/revalidate、sitemap 和 `llms.txt` 共用同一份服务端模板与站点配置解析结果，验证已发布版本一致且草稿/预览不进入公开索引。
- [x] 2.3 实现模板预览的 noindex、禁止缓存和短期上下文传递，验证预览令牌缺失、过期或 scope 不匹配时不返回草稿模板。

## 3. 站点设计配置领域与数据库

- [x] 3.1 在 content 归属边界增加站点设计配置 migration，保存环境、scope、locale、theme key、template key、状态、版本、生效时间、操作者、原因和幂等键，并通过临时 PostgreSQL migration 检查、唯一约束检查和回滚演练。
- [x] 3.2 实现 content 的配置实体、store、usecase 和校验端口，覆盖草稿、校验、发布、撤销、回滚、版本冲突和主题/模板原子发布，验证域层不依赖 Gin、SQL 类型或供应商 SDK。
- [x] 3.3 增加预览令牌的签发、scope 绑定、过期、撤销和审计记录，验证跨环境、跨 workspace、跨 locale 的令牌不能读取草稿。
- [x] 3.4 接入默认 global scope 回填，将当前默认主题和首页模板写为首个已发布版本，验证空配置、未知 key 和已撤销版本稳定回退默认配置。

## 4. User/Admin API 与契约

- [x] 4.1 增加公开 `GET /api/v1/site-design` 读取端点，只返回当前 scope、locale 的已发布最小字段，验证未授权请求、scope 缺失和跨 workspace 请求不会泄露草稿或内部元数据。
- [x] 4.2 增加 `/api/v1/admin/site-design` 草稿、校验、预览、发布、撤销和回滚端点，接入 AdminSession、角色权限、CSRF、幂等键、step-up 和审计，验证普通用户会话无法调用管理接口。
- [x] 4.3 更新 `contracts/openapi/saasforge-root.yaml`，运行 `pnpm contracts:generate` 和 `pnpm contracts:check`，核对 bundle、生成类型和 API client 与源契约一致。
- [x] 4.4 将发布、撤销和回滚成功事件连接到公开首页和 metadata 的缓存失效/重新验证入口，验证失败时保留旧版本、旧缓存和可追踪错误。

## 5. 后台设计配置页面

- [x] 5.1 新增 `/admin/design` 页面与独立后台导航入口，展示可用主题、模板、locale、scope、版本、校验结果和发布状态，验证后台页面不出现在用户端导航。
- [x] 5.2 实现草稿编辑、预览、发布、撤销和回滚交互，复用生成的 API client 并处理权限、CSRF、幂等冲突和失败回执，验证键盘导航、错误状态和移动端布局。
- [x] 5.3 将页面与 `page-plan.md`、spec、任务和 traceability 建立稳定映射，补充后台权限与审计验收证据，并通过文档链接和格式检查。

## 6. 集成验收与交付门禁

- [x] 6.1 增加前端单元/API 测试，覆盖主题 key 回退、SSR 无 hydration 错误、light/dark/system、跨 scope 隔离、模板白名单和版本幂等，验证受影响测试集通过。
- [x] 6.2 增加 Playwright 场景，覆盖公开首页模板切换、metadata/sitemap/`llms.txt` 一致性、预览 noindex、Admin/User 会话隔离和发布后回滚，验证真实登录路径与返回路径。
- [x] 6.3 在稳定集成基线上运行 `pnpm check`，由子 agent 记录命令、基线、环境、起止时间、退出状态和失败项，修复失败后先局部复验再重跑完整门禁。
- [x] 6.4 复核 proposal、specs、design、tasks、page-plan 和 traceability，确认所有实现任务有提交、验证证据和回滚说明，再更新任务状态并准备归档。

## 7. 共享按钮与表单控件

- [x] 7.1 盘点三端现有控件与页面级样式覆盖，在 docs/design 准备试点图稿并补入 page-plan 的映射，覆盖默认、错误和提交中状态。
- [x] 7.2 先以组件测试覆盖动作变体、同组等高与 field 档，再扩展共享 Button、Input，并按现有 shadcn/ui preset 补齐 Select、Textarea、字段标签与反馈组件，验证键盘选择、焦点和原生表单值。
- [x] 7.3 迁移后台配置中心与用户列表搜索栏，验证当前步骤主按钮、选中态、字段对齐、只读权限与提交结果。AI 供应商配置的业务流程按配置中心变更验收。
- [x] 7.4 逐批迁移其余后台表单、登录注册、工作空间及公开表单，核对既有字段名、已选值、自动填充、重复提交、失败重试和语言导航。
- [x] 7.5 从实际导航进入试点，在中英文、明暗主题和桌面及触屏视口实测可点击区域、长文案、键盘与读屏反馈。记录测试基线，集成后运行 pnpm check。

验收结果见[共享表单控件验收](../../../docs/development/evidence/2026-11-30-shared-form-controls.md)。

## Workflow follow-up

- 评审并确认所有规划产物后，运行 `$openspec-apply-change` 或 `/openspec-apply-change` 开始实现。
- 实现完成且所有任务、验证证据和提交满足仓库规则后，再单独执行 `$openspec-archive-change` 或 `/openspec-archive-change`。
