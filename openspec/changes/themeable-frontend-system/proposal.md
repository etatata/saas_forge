# Proposal

## Why

SaaSForge 当前已经具备 shadcn/ui、Tailwind CSS 4、语义化 CSS token 和暗色模式基础，但设计系统的切换仍主要依赖源码与构建配置，公开首页的页面结构也缺少可控的模板选择边界。需要把构建期的 shadcn preset、运行时品牌主题和公开落地页模板拆成可验证的配置能力，支持不同产品或 workspace 在不复制应用的情况下切换视觉系统，并保持 locale、SEO、prerender 和权限边界一致。

## What Changes

- 建立前端设计系统契约，统一维护 shadcn preset、字体、图标、组件风格和语义 token 的构建期配置。
- 在 Next.js 根布局接入受白名单约束的运行时主题 provider，支持 light、dark、system 以及产品级品牌主题，主题只通过语义 token 影响组件。
- 为主题配置定义校验、默认值、版本、缓存和回退规则，防止未知主题键、任意 CSS 注入和 workspace 之间的配置串用。
- 建立站点设计配置的草稿、校验、发布、撤销和回滚流程，原子地记录已发布主题 key、模板 key、locale、scope 和版本。
- 建立公开落地页模板注册表，模板由稳定 key、locale 能力、组件入口、版本和 SEO 约束组成。
- 由服务端根据已发布站点配置选择落地页模板，未知、未发布或不可用模板回退到默认模板，并保持首页 prerender、canonical、hreflang、sitemap 和 `llms.txt` 的发布边界。
- 为后台配置和预览提供独立权限与审计入口，用户端只读取已发布配置，后台页面不复用用户端导航。
- 为主题切换、暗色模式、模板回退、locale 隔离、租户隔离、SEO 和可访问交互补充自动化验证。

统一公开站点、用户端和后台的按钮、输入框、选择框、多行输入与字段反馈。沿用当前 shadcn/ui preset，先迁移配置中心和后台用户搜索栏，再按功能推广。本次控件迁移只涉及前端展示与交互，配置发布权限、数据契约和业务校验继续由原 feature 负责。

以下内容不在本次范围内：直接改写业务页面文案、引入新的 CSS-in-JS 运行时、允许管理员上传任意 JSX/CSS、为每个客户复制一套 Next.js 应用、或替换现有公开内容发布工作流。

## Capabilities

### New Capabilities

- `frontend-design-system`: 管理 shadcn preset 与运行时语义主题，包括字体、图标、token、明暗模式、配置校验、版本和隔离边界。
- `site-design-config`: 管理站点主题与落地页模板选择的 scope、草稿、发布、撤销、回滚、审计和只读权限。
- `landing-template-registry`: 管理公开落地页模板注册、服务端渲染与模板回退，并约束 locale、SEO、prerender 和索引行为。

### Modified Capabilities

- 无。现有 `establish-saasforge-template` 保留为已完成的 SaaSForge 基线，本变更通过新能力与其集成。

## Impact

- 前端影响 `apps/web/components.json`、`apps/web/app/globals.css`、`apps/web/app/layout.tsx`、`apps/web/components/theme-provider.tsx`、公开首页路由、主题配置模块和模板注册模块。
- 后端需要在归属模块内增加站点设计配置的读取、校验、版本、发布和审计端口，并由 User API 与 Admin API 分别提供只读和管理入口。
- 数据库需要保存已发布主题和模板选择的版本化配置，并保证 workspace、locale、环境和发布时间边界。
- 内容与 SEO 生成链路需要消费已发布模板和主题元数据，保持 canonical、hreflang、sitemap、`llms.txt` 与 prerender 的一致性。
- 验证需要覆盖 shadcn preset 应用后的 token 新鲜度、Next.js 服务端渲染、移动端和键盘交互、跨 workspace 隔离、未发布回退、审计和失败复验。
