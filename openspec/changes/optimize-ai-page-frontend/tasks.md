# Tasks

## 1. 查询生命周期与客户端导航

- [x] 1.1 在用户端测试中先覆盖 workspace 切换、分页、重试、请求取消和过期响应丢弃，验证新增断言在当前实现下能够暴露 render-phase 更新或旧结果覆盖问题。
- [x] 1.2 重构 `useWorkspacePage` 的查询派生、请求 key、AbortController 和结果提交边界，保留加载、空状态、错误、重试和分页行为，并通过 1.1 的测试。
- [x] 1.3 将 `UserSidebar` 的内部页面地址迁移到客户端导航原语，保留 `beforeNavigate`、`aria-current`、locale 和 workspace 路径生成规则，并通过用户侧边栏测试、类型检查和目标文件 lint。

## 2. AI 页面主题语义与交互状态

- [x] 2.1 盘点 AI 目录、运行记录、侧边栏、分页和重试中的颜色与状态 class，增加 light、dark、system、品牌主题、focus-visible、disabled 和 reduced-motion 的失败测试或静态断言，验证当前实现缺少的主题边界。
- [x] 2.2 将页面状态、链接、卡片、表格、错误反馈和控件样式收敛到现有主题 registry 的语义 token，补齐 hover、active、focus-visible、disabled 和错误反馈，并通过主题相关测试与目标文件 lint。
- [x] 2.3 在可用浏览器中验证 `saasforge-default`、`saasforge-midnight`、light、dark 和 system 组合，检查文本、边框、焦点环和禁用状态可读且无 hydration 或强制动画回归，记录验证结果。

## 3. 响应式布局与触屏操作

- [x] 3.1 为 AI shell、侧边栏、主内容区和目录卡片建立窄屏到宽屏的布局约束，验证 375、640、768 和 1280 CSS px 下卡片排列、间距和长文案行为符合 `user-ai-surface` 规范。
- [x] 3.2 将运行记录表格的横向溢出限制在表格容器内，处理长 run ID、provider、workflow 和 status，并通过超宽数据的视口场景验证页面根节点不产生无意横向滚动。
- [x] 3.3 为侧边栏、分页、重试和图标操作补齐至少 44 × 44 CSS px 的 coarse-pointer 点击区域和 accessible name，并通过键盘和触屏视口场景验证独立触发与焦点顺序。

## 4. 集成验收

- [ ] 4.1 在稳定工作区运行用户端聚焦测试、类型检查和目标组件 lint，验证查询、导航、主题和布局改动通过既有测试集。
- [ ] 4.2 在可用浏览器中从真实 locale/workspace 路径进入 AI 页面，组合中英文、长文案、明暗主题、reduced-motion、窄屏和宽屏场景，记录页面滚动边界、控件尺寸、导航和请求结果。
- [ ] 4.3 在所有聚焦检查通过后运行 `pnpm check`，记录基线、环境、起止时间、退出状态和失败项，修复失败后先局部复验再更新本变更任务状态。

## Workflow follow-up

- 评审并确认所有规划产物后，运行 `$openspec-apply-change` 或 `/openspec-apply-change` 开始实现。
- 每个实现任务完成后创建只包含该任务改动的 Git commit，再勾选对应任务。
- 实现、验证和证据完成后，单独执行 `$openspec-archive-change` 或 `/openspec-archive-change`。
