# Design

## Context

目标路由由 `WorkspaceCatalogConsole` 渲染，目录和运行记录共用 `useWorkspacePage`。当前查询范围变化时会在渲染阶段调用状态更新，侧边栏内部地址使用原生 anchor，页面虽有加载、空状态、错误、重试和分页状态，但请求过期结果、整页导航和窄屏长文本仍需要收敛。

前端已有 `ThemeProvider`、`data-theme`、`themeRegistry`、Tailwind CSS 4 语义 token、`prefers-reduced-motion` 和 shadcn/ui Button。设计只复用这些边界，不增加新的主题运行时、CSS-in-JS 或布局依赖。页面映射沿用用户端工作区 AI 路由，不新增页面。

## Goals / Non-Goals

**Goals:**

- 让目录和运行记录只提交当前查询对应的请求，并安全处理取消、重试、workspace 切换和过期响应。
- 让工作区内部导航使用客户端切换，同时保留 locale、workspace、返回拦截和普通链接可访问性。
- 让 AI 页面所有视觉状态都消费已登记主题的语义 token，并覆盖暗色、亮色、品牌主题、焦点、禁用和 reduced-motion。
- 让窄屏页面没有页面级横向溢出，长文本、卡片、侧边栏和运行表格在桌面与触屏视口中可用。
- 为受影响组件补充可自动验证的性能、主题、键盘和视口验收。

**Non-Goals:**

- 不实现 AI 参数表单、运行创建、运行详情、provider 选择或 credits 业务。
- 不改变用户端菜单信息架构，不新增 AI 运行记录菜单项。
- 不改变 User API、Admin API、AI 执行、计费和会话权限契约。
- 不替换全局主题 registry，不引入新的设计 token 命名体系。

## Decisions

### 统一查询状态的派生与提交边界

保留 `useWorkspacePage` 作为目录、运行记录和 credits 页面共享入口。查询输入由 `scope`、`workspaceId` 和 `cursor` 组成，组件渲染时只派生当前有效查询，不直接调用状态 setter。输入变化通过 effect 或等价的事件边界重置游标，加载 effect 为每次查询创建 `AbortController`，提交结果前同时检查请求未取消且查询 key 仍匹配。

选择这个边界是因为它能一次修复三个调用方的重复问题，并保留现有 LoadState、重试和分页 API。替代方案是为每个页面单独实现请求状态，这会复制取消、过期响应和错误转换逻辑。不能只删除 render-phase setter 而不增加查询 key 检查，否则快速切换 workspace 时旧响应仍可能覆盖新页面。

### 内部链接使用客户端导航原语

`UserSidebar` 的内部路径使用 Next.js 客户端链接组件，`beforeNavigate` 继续在点击事件边界执行并可阻止导航。链接仍保留普通 href、键盘激活、`aria-current` 和当前 locale/workspace 生成规则。组件不为外部链接或非导航按钮增加客户端封装。

选择客户端导航是为了减少整页加载并保留应用上下文。替代方案是继续使用原生 anchor，仅依靠浏览器缓存，无法满足页面内部导航的性能目标。分页和重试仍是按钮动作，不把数据加载伪装成链接。

### 主题只通过现有语义 token 表达

审查 `user-console.tsx`、`user-sidebar.tsx` 和相关 UI 组件的 class，保留 `bg-background`、`text-foreground`、`bg-card`、`text-muted-foreground`、`border-border`、`text-destructive`、`ring` 等语义角色。新增或调整的 hover、focus-visible、active、disabled 和错误状态必须使用 registry 已覆盖的 token。不得为 AI 页面新增直接的十六进制、RGB 或只在 `.dark` 下成立的颜色。

服务端提供的 `data-theme` 和客户端 `ThemeProvider` 继续负责主题版本与外观模式。实现只校验 AI 页面在 `saasforge-default`、`saasforge-midnight`、light、dark 和 system 组合下的可读性，不修改主题 registry 的数据模型。替代方案是在页面内增加主题判断分支，这会绕过现有发布和回退边界。

### 移动端采用单一内容流与容器内滚动

桌面保持侧边栏和主内容分栏，窄屏将侧边栏作为顶部区域，主内容使用 `min-w-0` 和较小内边距。目录卡片使用单列到双列的断点，卡片内容对长 code、workflow、provider、status 和 run ID 使用可换行或受控截断。运行记录表格保留表格语义，将横向滚动限制在带 `overflow-x-auto` 的容器内，不给页面根节点制造横向滚动。

触屏导航、分页、重试和图标操作复用 Button 的 coarse-pointer 最小尺寸能力，文本链接提供足够 padding。替代方案是把所有内容压缩成固定列宽或在移动端隐藏字段，这会损失运行记录可读性和操作可达性。

### 验收以组件测试和视口场景组合

请求逻辑使用现有 Node test 约定验证查询 key、取消、旧响应丢弃、重试和分页。组件静态检查验证内部链接使用客户端导航、class 不包含硬编码颜色、关键状态包含 `focus-visible` 和禁用反馈。浏览器场景在 375、640、768 和 1280 CSS px 视口下组合 zh-CN/en-US、light/dark/system、长文案和表格超宽数据，检查 `document.documentElement.scrollWidth === document.documentElement.clientWidth`，并验证表格容器可以独立滚动。

## Risks / Trade-offs

- [Risk] 客户端链接切换可能改变现有 beforeNavigate 行为 → 保留点击捕获、默认 href 和测试中的阻止路径，先验证 settings、notifications、billing 等共享侧边栏页面。
- [Risk] 查询状态重构造成首屏重复请求 → 使用稳定查询 key 和单一 effect 提交请求，并覆盖首次加载、workspace 切换和 retry 计数测试。
- [Risk] 长文本换行导致卡片高度差异变大 → 卡片采用自然高度，保留网格间距，不使用会隐藏关键信息的固定高度。
- [Risk] 某个主题 token 在 AI 页面组合下对比度不足 → 复用主题 registry 的可访问性校验，并在两套品牌主题和两种外观模式下做对比度与焦点验收。
- [Risk] 仅依赖源码检查无法发现真实浏览器溢出 → 在可用浏览器环境运行视口场景，并保留无法启动浏览器时的明确验证记录。

## Migration Plan

1. 先为 `useWorkspacePage`、`UserSidebar` 和 AI 页面建立失败测试，固定当前分页、错误和导航行为。
2. 实现查询状态与客户端导航调整，局部运行用户端测试、类型检查和 lint。
3. 按语义 token 盘点并调整 AI 页面状态样式，验证主题 registry、focus-visible 和 reduced-motion 组合。
4. 调整侧边栏、shell、卡片和表格的响应式约束，运行多视口浏览器场景和长文案场景。
5. 在稳定基线上运行受影响测试和 `pnpm check`。若出现回归，先回滚页面组件改动，主题 registry 和后端契约不需要迁移。

## Open Questions

无。AI 执行表单、运行详情和运行记录菜单入口留给后续独立变更，不影响本变更的技术路径。
