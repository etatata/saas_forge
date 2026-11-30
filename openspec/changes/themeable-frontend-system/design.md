# Design

## Context

当前 `apps/web/components.json` 使用 `base-nova`、`neutral` 和 CSS variables，`app/globals.css` 已提供 shadcn/Tailwind 4 语义 token，`components/theme-provider.tsx` 只通过 `next-themes` 管理 light、dark 和 system。`app/[locale]/page.tsx` 仍是固定首页，公开内容和 SEO 由 `backend/internal/content` 维护，数据库和 API 尚未提供站点设计配置。现有 `/admin/templates` 属于内容目录，不能承担设计系统配置职责。

本变更需要同时跨越构建期前端配置、Next.js 服务端渲染、站点配置发布、内容索引和后台权限。相关行为由 `specs/frontend-design-system/spec.md`、`specs/site-design-config/spec.md` 和 `specs/landing-template-registry/spec.md` 约束。

## Goals / Non-Goals

**Goals:**

- 让 shadcn preset、字体、图标和基础 token 有明确的构建期入口，并保留现有组件 API 的可验证迁移路径。
- 让运行时主题只切换已登记的语义 token，支持 light、dark、system 和品牌主题，并在服务端渲染时确定初始主题。
- 让主题 key 和 landing template key 通过同一份已发布站点设计配置原子生效。
- 让公开首页、metadata、prerender、sitemap 和 `llms.txt` 使用同一 scope、locale 和发布版本。
- 让后台拥有独立的草稿、预览、发布、撤销和回滚入口，并保留审计和幂等语义。

**Non-Goals:**

- 不把 shadcn 的 `style` 当作运行时数据库字段。Vega、Nova、Maia、Lyra、Mira 等 style 可能改变组件结构和依赖，属于构建期迁移。
- 不把任意 CSS、JSX、脚本或外部资源 URL 写入数据库并在页面执行。
- 不在本变更中重写公开内容模型、文案编辑器、域名验证流程或每个 workspace 的独立站点部署。
- 不把后台 `/admin/templates` 内容目录改造成设计系统入口。

## Decisions

### 构建期采用 shadcn preset 的局部应用

`components.json` 继续作为设计系统构建入口。实施时优先使用 shadcn CLI 的 preset 局部应用，仅更新 theme 和 font，再人工检查 `components.json`、`app/globals.css`、字体导入和组件 diff。基础组件的结构与导入路径保持现有契约，组件 style 迁移需要单独任务、单独 diff 和回滚点。

选择局部应用是因为完整 preset 可能同时改变组件结构、间距、字体、图标库和实现库，容易把一次主题更换扩大成组件迁移。运行时不能读取 `style` 字段，也不能把 preset code 作为用户可编辑配置。

### 运行时主题使用白名单 registry 与 `data-theme`

前端维护代码内 `ThemeKey` 注册表。每个 key 对应完整的语义 token 集合，包含 light 和 dark 变体、圆角、字体引用和可访问性元数据。数据库只保存 key、版本和 scope，不保存 CSS 字符串。

`next-themes` 继续使用 `class` 管理 light、dark 和 system。品牌主题由服务端在 `<html>` 上写入 `data-theme`，客户端 provider 只负责用户外观偏好和 hydration 后的同步，不把 `data-theme` 交给 `next-themes`。CSS 使用 `[data-theme="..."]` 与 `.dark` 的组合选择器覆盖语义 token，组件仍只引用 `bg-background`、`text-foreground`、`border-border` 等语义角色。

服务端根据已发布配置解析 `ThemeKey`，未知、撤销、缺失或校验失败时使用默认 key，并记录回退原因。客户端不会动态 import 数据库提供的模块，也不会接受未登记的 CSS 属性或资源地址。

### 站点配置由 content 领域维护，发布以聚合版本为单位

站点设计配置归属 `backend/internal/content`，因为它和公开内容、locale、发布版本、metadata 以及索引生命周期共同变化。跨领域逻辑通过 content 的 usecase 和端口实现，HTTP handler 只负责协议解码、会话和错误映射。

数据库使用版本化的站点设计配置记录，至少包含环境、scope 类型、scope 标识、locale、主题 key、模板 key、状态、版本、生效时间、操作者、原因和幂等键。主题与模板在同一发布事务中写入，避免页面出现主题已经切换而模板仍是旧版本的组合。预览令牌单独保存过期时间、scope、locale 和撤销状态。

首个公开首页使用 global scope。workspace scope 只有在已有域名或公开站点映射明确解析出 workspace 后才启用，不能从任意 URL 参数推断 workspace。User API 或公开读取端点只返回已发布的最小字段，Admin API 承担草稿、校验、预览、发布、撤销和回滚。

### Landing template 采用静态注册表与服务端解析

前端维护 `LandingTemplateKey` 到 Server Component 的静态注册表。每个注册项声明支持的 locale、SEO 能力、版本和内容依赖。`app/[locale]/page.tsx`、`generateMetadata`、sitemap 和 `llms.txt` 共用同一个服务端配置解析结果和模板元数据。

模板解析顺序固定为 scope、locale、已发布版本、模板注册表和默认回退。未知、未发布、已撤销、locale 不支持或解析异常时使用同 locale 的默认模板，并产生可观测的回退事件。预览只在后台权限和短期令牌同时有效时读取草稿，并显式输出 noindex、禁止缓存和禁止公开索引的标记。

### API 与页面边界保持现有 surface 隔离

公开读取增加只返回已发布配置的 `/api/v1/site-design` 端点，必要的 scope 通过已验证的域名或服务端上下文解析。后台管理增加 `/api/v1/admin/site-design` 资源，沿用 AdminSession、CSRF、权限、step-up 和幂等键。OpenAPI 源文件先修改，再运行契约生成，生成的 schema 和 API client 不手工编辑。

后台新增独立 `/admin/design` 页面和导航入口，展示主题、模板、locale、版本、校验结果、预览和发布记录。用户端导航只复用已生效的基础主题 token，不接入后台设计配置入口。

### 发布后的缓存与 SEO 使用同一版本标识

站点设计配置的读取结果、公开首页和 metadata 使用包含环境、scope、locale、主题版本和模板版本的缓存标签。发布、撤销和回滚成功后只重新验证受影响的公开页面，失败时保留旧版本和旧缓存。页面响应、canonical、hreflang、sitemap 和 `llms.txt` 都从同一个已发布解析结果生成，草稿和预览不进入公开索引。

### Shared shadcn/ui form controls

以 `apps/web/components.json` 的 base-nova 配置和 `@/components/ui` 为入口。复用现有 Button、Input，按同一 preset 引入 Select、Textarea 和字段布局所需的 shadcn/ui 组件。在共享层组合标签、说明、错误与控件 ID。页面传递动作变体、尺寸、字段值和事件，页面样式只处理排列、宽度与响应式换行。色值来自当前主题，按钮的场景与尺寸对应关系以行为规范为准。

Button 增加供同排字段使用的 `size="field"`。Input、Select 触发器和 Textarea 复用背景、边框、焦点与错误 token，多行控件按内容调整高度。表单选择维持 name/value、默认值、重置、禁用与 FormData 行为；语言切换保留链接地址、当前语言标记和键盘导航。文本输入继续支持 type、自动填充、只读和浏览器校验。

字段错误由所属业务提供，字段布局通过关联的 label、aria-describedby 与 aria-invalid 呈现。提交处理由原表单管理，提交中锁定重复提交并显示动作进度，失败保留可重试的输入。优先在配置中心和用户搜索栏核验，再逐批替换其余后台筛选、登录注册、工作空间和公开表单。

## Risks / Trade-offs

- [Risk] 完整 shadcn preset 可能改写大量组件并造成不可控的视觉回归 → 首次只应用 theme/font，保留组件 style 迁移为显式任务，并在 diff、截图和组件测试通过后再启用。
- [Risk] SSR 初始主题与客户端偏好不一致会产生闪烁或 hydration 错误 → 服务端先写 `data-theme`，`next-themes` 只管理 appearance class，hydration 使用相同的已发布版本和 `suppressHydrationWarning`。
- [Risk] workspace scope 与公开域名解析不完整会导致错误租户主题 → 首期默认 global scope，workspace scope 只有通过现有域名映射端口解析成功才允许读取，所有缓存键带 scope 标识。
- [Risk] 模板版本与内容发布版本不同步会使 SEO 页面引用过期内容 → 发布聚合同时校验模板能力和内容版本，metadata、prerender、sitemap 与 `llms.txt` 复用同一解析服务。
- [Risk] 主题 token 组合缺少对比度或焦点状态 → 发布前执行 token schema、对比度、键盘焦点和 reduced-motion 校验，失败版本不能进入 published。
- [Risk] 管理员重复提交造成重复发布或重新验证 → 所有写操作要求 scope 级幂等键，数据库唯一约束与审计查询共同保证重试返回原结果。

## Migration Plan

1. 先固定当前 `base-nova`、`neutral`、Inter、Geist Mono 和现有 CSS token 为默认构建期清单，建立默认 `ThemeKey` 与默认 `LandingTemplateKey`，不改变公开首页输出。
2. 增加主题和模板注册表、解析器、默认回退与前端 provider。此阶段只使用代码内默认配置，验证 SSR、hydration、dark/light、键盘和移动端行为。
3. 增加站点设计配置迁移、content usecase、User/Admin API、OpenAPI 生成文件和 `/admin/design` 页面。回填 global scope 的当前默认主题与首页模板为首个已发布版本。
4. 开启公开端读取已发布 global scope，接入发布后的缓存失效、metadata、prerender、sitemap 和 `llms.txt`。确认回退路径后再开放 workspace scope。
5. 若需要回滚，先将 feature flag 或 global scope 发布版本切回默认配置，再保留数据库中的历史版本和审计记录。构建期 preset 回滚使用对应 Git commit，不能通过运行时数据库覆盖构建期组件代码。

