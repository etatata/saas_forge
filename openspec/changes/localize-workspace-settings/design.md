# Design

## Context

当前页面由 `WorkspaceSettings`、`WorkspaceFiles` 和 `RestrictionNotice` 组合，团队页由 `TeamSettings` 和 `MemberFeeSettings` 组合。`WorkspaceSettings` 没有使用翻译入口，`WorkspaceFiles` 在组件内维护两套文案，限制提示和费用上限组件包含中文字符串。`WorkspaceStore` 与 `TeamStore` 还会把中文错误、成功提示和重试提示写入状态，页面直接显示这些字符串。

页面位于 `workspace-default-navigation` 的 WDN-004 和 WDN-005，用户端 locale Provider 已由 `adopt-next-intl` 提供。设计需要保持现有空间切换、默认空间更新、权限判断、幂等键和认证回跳行为。

## Goals / Non-Goals

**Goals:**

- 为工作空间设置和团队关联流程建立单一的 `workspace` 消息边界。
- 让 Store 状态携带稳定的消息标识和插值数据，由页面按当前 locale 翻译展示。
- 用显式 locale formatter 展示邀请有效期。
- 在 `zh-CN` 与 `en-US` 下覆盖正常、加载、失败、鉴权、受限和确认对话框状态。
- 保留现有路由、服务端权限、API 错误 code、会话和空间切换副作用。

**Non-Goals:**

- 不改变 User API、Admin API、Worker、数据库或认证协议。
- 不新增用户或空间语言偏好，也不把当前页面语言写入 profile。
- 不迁移 CMS 内容、用户输入、AI 输出或站点结构化配置。
- 不改变空间设置与团队设置的页面信息架构和权限矩阵。

## Decisions

### 使用现有 `workspace` namespace，按页面域拆分 key

在两份消息目录的 `workspace` 下增加设置页、文件、限制提示、费用上限和状态反馈所需的稳定 key。角色、邀请状态和错误状态使用代码或枚举作为 key 的输入，避免在组件中存储翻译后的角色名称。

选择扩展现有 namespace，是因为团队设置已经使用 `useTranslations("workspace")`，可以让两个页面共享角色、成员和状态术语。单独建立新的顶层 namespace 会造成同一工作空间概念重复维护。

### Store 只提供稳定消息描述

将 `WorkspaceStore` 和 `TeamStore` 的展示消息改为稳定的消息描述，例如消息 key、错误 code 和插值值。网络层继续抛出 `AuthError` 及其原始 code，Store 只负责把未知异常归一为通用稳定 key。页面使用 `useTranslations` 将消息描述转换成当前语言的文本。

保留请求并发、AbortController、幂等键、权限判定和现有状态转换。测试从断言中文字符串改为断言稳定消息 key 或 code，避免 API client 层绑定某一种语言。若需要兼容现有调用方，在迁移期间可保留旧字段作为内部兼容值，但页面不得直接显示该字段。

### Client 组件直接消费当前 Provider

`WorkspaceSettings`、`WorkspaceFiles`、`RestrictionNotice` 和 `MemberFeeSettings` 使用 `useTranslations("workspace")` 或其子 namespace。路由传入的 `locale` 继续用于安全路径构造和显式格式化，不通过浏览器语言推断页面语言。

不在每个组件内继续维护 `en-US`/`zh-CN` 常量对象。这样可以由现有消息完整性测试统一检查 key 和插值参数。

### 日期使用显式 locale formatter

团队邀请有效期使用 `next-intl` formatter 或显式 `Intl.DateTimeFormat(locale)` 生成日期文本，并把格式化结果作为插值传给消息。格式化只影响展示，服务端时间戳和 API 数据保持不变。

### 以静态扫描和组件状态测试双重验收

增加两类验证。第一类检查两个 catalog 的 namespace、key 和插值参数一致，并扫描目标工作空间组件不再包含固定中文文案。第二类在两种 locale 下渲染代表性状态，验证标题、按钮、错误、对话框、限制提示和日期均使用当前语言。

不把全仓库所有历史中文字符串作为本变更门禁，扫描范围限定在 WDN-004、WDN-005 对应组件及其 Store，避免把无关业务内容混入本变更。

### 保留页面计划与导航边界

不新增页面图稿和导航入口。实现与验收引用 `workspace-default-navigation/page-plan.md` 的 WDN-004、WDN-005，设置页继续由 `UserSidebar` 的设置入口发现，团队页继续保留直接路由和权限校验。

## Risks / Trade-offs

- [Risk] Store 状态从展示字符串改为消息描述会影响现有单元测试和潜在调用方 → [Mitigation] 先检索所有引用，更新 API client 测试和两个页面，保留过渡字段直到引用清零。
- [Risk] 某些 `AuthError` code 缺少具体翻译 → [Mitigation] 建立 code 到稳定 key 的显式映射，未知 code 统一落到当前 locale 的通用失败提示，并在测试中覆盖未知 code。
- [Risk] 组件内文案迁移遗漏导致英文页面仍出现中文 → [Mitigation] 对目标目录执行固定中文扫描，并在 `en-US` 浏览器验收中覆盖初始、错误和对话框状态。
- [Risk] 日期格式在服务器渲染和客户端渲染间不一致 → [Mitigation] 使用 next-intl formatter 或传入同一 locale，避免读取运行时默认语言，并增加两种 locale 的格式化断言。
- [Risk] 文件区和限制提示的消息 key 与团队页术语不一致 → [Mitigation] 由 `workspace` namespace 统一维护术语，消息完整性检查同时覆盖所有关联组件。

## Migration Plan

1. 先为 Store 消息描述和两个 locale catalog 编写失败测试，锁定错误 code、状态 key 和插值参数。
2. 修改 `WorkspaceStore`、`TeamStore` 及其测试，使状态携带稳定消息描述，保持请求和权限行为不变。
3. 迁移 `WorkspaceSettings` 的正常、加载、鉴权、错误、创建和切换流程，再迁移文件区、限制提示和费用上限组件。
4. 将团队邀请日期改为显式 locale formatter，并补齐 `en-US` 与 `zh-CN` 状态渲染测试。
5. 运行目标目录中文扫描、消息完整性测试、前端专项检查和真实登录页面验收。
6. 在最终稳定基线上运行 `pnpm check` 与 OpenSpec 严格校验。

回滚时恢复组件原有消息读取方式和 Store 展示字段即可。路由、API、数据库和会话数据无需回滚。

## Open Questions

无。消息 namespace、Store 消息边界、日期格式化方式和验收范围已足以支持任务拆分。
