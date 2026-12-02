# Tasks

## 1. 总览契约与权限读取模型

- [x] 1.1 在 Admin overview OpenAPI 源契约中定义 `attention`、`health`、`recent` 和 `destinations` 的响应结构、状态枚举、更新时间、摘要参数与受控 section key，并先编写契约失败测试，验证生成前的必填字段、未知状态和未知目标会被拒绝，完成后创建对应 Git commit
- [x] 1.2 根据设计中的 Open Question 盘点现有 Admin API 的稳定只读端点，确定首批待办、健康和最近活动数据源，无法稳定读取的来源标记为 `unavailable`，用单元测试记录数据源映射和缺失来源行为，完成后创建对应 Git commit
- [x] 1.3 实现权限过滤的 Admin overview usecase、语义只读 port 与聚合适配器，禁止直接在 HTTP 层写 SQL 或跨模块实现业务规则，使用测试覆盖管理员权限子集、无权限摘要、部分失败和脱敏计数，完成后创建对应 Git commit
- [x] 1.4 将契约生成 bundle 和 TypeScript 类型更新到源契约，运行 `pnpm contracts:generate` 及生成文件新鲜度检查，确认 Admin API client 可以只依赖生成类型，完成后创建对应 Git commit

## 2. 总览页面与本地化状态

- [x] 2.1 先为 Admin overview API client 和页面状态编写失败测试，覆盖 loading、empty、error、unavailable、partial success、retry、权限过滤和受控目标路径，确认测试在实现前按预期失败，完成后创建对应 Git commit
- [x] 2.2 实现 Admin overview API client 和任务导向总览组件，仅展示高频、待处理、最近使用和健康摘要，移除完整模块目录的重复卡片，使用 `localizedAdminHref` 根据 section key 生成当前 locale 路径，运行前端专项测试验证状态和跳转行为，完成后创建对应 Git commit
- [x] 2.3 在 `en-US` 与 `zh-CN` 的 Admin message catalog 中补齐新状态、计数、更新时间、重试、不可用和无数据文案，运行 locale key、ICU placeholder 与 Admin 页面渲染测试，确认两种 locale 不出现缺失消息，完成后创建对应 Git commit
- [x] 2.4 用现有语义主题 token 完成卡片状态、焦点、错误和操作反馈样式，覆盖亮色、暗色、品牌主题和 reduced-motion，运行主题快照或组件测试并检查无硬编码颜色对比问题，完成后创建对应 Git commit

## 3. 导航、响应式与可访问性

- [x] 3.1 先为 AdminShell 编写失败的桌面与窄屏交互测试，覆盖当前项、抽屉打开关闭、Escape、焦点返回、`aria-expanded`、键盘顺序、coarse pointer 目标尺寸和无固定高度内滚动，确认测试在实现前按预期失败，完成后创建对应 Git commit
- [x] 3.2 实现桌面固定侧栏与窄屏抽屉导航的分层交互，保留权限过滤、当前 locale、深链接和当前 section 状态，移除窄屏固定高度滚动容器并为导航项提供稳定图标语义，运行响应式与可访问性专项测试，完成后创建对应 Git commit
- [x] 3.3 为总览与导航补充页面映射和实现说明，维护本变更的 `page-plan.md`，标记 `/[locale]/admin`、AdminShell、总览摘要和导航抽屉的归属、路由与适用范围，检查链接和条目与源码入口一致，完成后创建对应 Git commit

## 4. 集成验收与证据

- [x] 4.1 在最终实现基线上运行 Admin overview、AdminShell、API 契约、权限、locale、主题和可访问性聚焦检查，失败时先局部复验并保留命令、基线、环境、起止时间、退出状态和失败项，全部通过后创建对应 Git commit
- [x] 4.2 通过真实 Admin Host 验收 `/[locale]/admin`，覆盖 `zh-CN`、`en-US`、管理员权限子集、无数据、部分失败、重试、亮暗主题，以及 390、640、768 和 1280 宽度的导航与跳转，记录可复现的验证证据并核对没有重复完整模块目录
- [x] 4.3 由子 agent 在已集成的最终基线上运行一次 `pnpm check`，主 agent 核对完整门禁结果与本变更覆盖范围，修复失败后重新运行受影响检查和完整门禁，确认通过后更新本变更证据并创建最终 Git commit

## Workflow follow-up

- 在代码实现、聚焦验证、真实浏览器验收和完整门禁均完成后，再按仓库 OpenSpec 流程同步或归档本变更。

## Verification evidence

- 4.1 聚焦检查在提交 `396a682` 后通过，包含 Web typecheck、Admin overview/AdminShell/locale/theme/route/smoke 测试 16/16、API client 测试 10/10、OpenAPI 契约测试 5/5，以及相关 Go 包测试。
- 4.2 真实 Admin Host 验收通过，报告目录为 `.local/saasforge-e2e/2026-12-02T20-27-14.848Z-32422`。验收覆盖管理员激活、MFA、会话隔离、权限子集、`/api/v1/admin/overview`、语言切换、亮暗媒体模式、390/640/768/1280 宽度、移动抽屉、Escape 关闭和桌面导航。临时测试夹具补充复制 `i18n` 与 `messages` 目录后运行，源测试脚本已恢复。
- 4.3 `bash scripts/check.sh` 在集成最终基线上通过，覆盖 OpenAPI、全量 Go 测试、Web 测试 191/191 和边界检查。`pnpm check` 的包装命令受 pnpm registry signature verification 阻塞，等价脚本已直接执行并通过。
