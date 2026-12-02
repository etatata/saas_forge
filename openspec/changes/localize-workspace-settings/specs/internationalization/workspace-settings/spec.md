# Spec Delta

## Purpose

为用户端工作空间设置提供完整且可验收的 `zh-CN` 与 `en-US` 界面语言支持，使正常操作、权限反馈、异常恢复和关联团队管理都遵循当前 URL locale。

## ADDED Requirements

### Requirement: 工作空间设置使用当前 URL locale

工作空间设置页面 SHALL 使用当前 URL 中的 `zh-CN` 或 `en-US` locale 展示所有固定界面文案，包括标题、导航、空间列表、角色、表单、按钮、对话框、空状态和无障碍标签。

#### Scenario: 英文空间设置页面

- **WHEN** 用户访问 `/en-US/app/workspaces/{wid}/settings` 且空间信息读取成功
- **THEN** 页面标题、空间切换、列表、当前空间信息和操作控件均显示英文，且不显示固定中文文案

#### Scenario: 中文空间设置页面

- **WHEN** 用户访问 `/zh-CN/app/workspaces/{wid}/settings` 且空间信息读取成功
- **THEN** 页面固定文案显示为简体中文，且页面结构与英文 locale 保持一致

### Requirement: 设置流程状态保持 locale 一致

工作空间设置页面 SHALL 使用当前 URL locale 展示加载、鉴权要求、读取失败、保存失败、创建空间、重试和未保存修改确认等状态，并 SHALL 将稳定错误 code 映射为对应语言的用户提示。

#### Scenario: 英文页面读取失败

- **WHEN** 英文空间设置页面读取空间信息失败或要求登录
- **THEN** 加载、错误、登录和重试文案均显示英文，且页面保留安全的当前空间回跳地址

#### Scenario: 英文页面创建空间

- **WHEN** 用户在英文页面打开创建空间对话框并提交有效名称
- **THEN** 对话框标题、字段标签、校验提示、提交中状态、成功反馈和取消操作均显示英文

#### Scenario: 未保存修改后切换空间

- **WHEN** 用户修改空间名称后请求切换到另一空间
- **THEN** 确认对话框使用当前 URL locale 展示保存、放弃和取消操作，且原有保存与切换权限规则保持不变

### Requirement: 关联工作空间操作使用同一 locale

限制提示、成员费用上限操作和团队邀请相关的固定文案 SHALL 使用当前 URL locale。邀请有效期 SHALL 按当前 URL locale 和明确的区域格式展示。

#### Scenario: 受限空间显示提示

- **WHEN** 当前空间被平台限制且用户访问空间设置
- **THEN** 限制说明和相关状态文案使用当前 URL locale，且用户仍可查看已有内容

#### Scenario: 团队邀请显示有效期

- **WHEN** 用户在团队设置的待处理邀请列表中查看邀请
- **THEN** 邀请状态、角色和有效期说明使用当前 URL locale，日期格式不依赖浏览器默认语言

#### Scenario: 成员费用上限操作失败

- **WHEN** 所有者在团队设置中读取或保存成员费用上限失败
- **THEN** 错误、重新读取、重新验证、保存和关闭文案使用当前 URL locale，且原操作的幂等与权限行为保持不变

### Requirement: 两种 locale 的消息契约完整

工作空间设置所需的固定消息 SHALL 在 `zh-CN` 和 `en-US` catalog 中具备相同的 key 集合和插值参数集合。缺失消息 SHALL 在测试或构建门禁中失败，不得静默回退到另一种语言或组件硬编码文案。

#### Scenario: 消息 key 不完整

- **WHEN** 任一 locale 缺少工作空间设置所需的消息 key 或插值参数
- **THEN** 消息完整性检查失败并指出缺失的 locale、namespace 和 key

#### Scenario: 两种 locale 正常渲染

- **WHEN** `zh-CN` 和 `en-US` catalog 均包含完整消息契约
- **THEN** 设置页及关联组件可以在两种 locale 下渲染，并保留相同的交互状态和权限边界

### Requirement: 保留设置页面路由与权限边界

国际化 SHALL 保留 `/[locale]/app/workspaces/[wid]/settings` 和 `/[locale]/app/workspaces/[wid]/settings/team` 路由、空间切换行为、默认空间更新、会话、权限校验和 API 契约。

#### Scenario: 切换 locale 后访问同一空间

- **WHEN** 用户从 `zh-CN` 切换到 `en-US` 的同一空间设置地址
- **THEN** 页面仅改变界面语言，继续使用同一空间、同一会话和同一权限结果

#### Scenario: 成员权限不足

- **WHEN** 普通成员访问团队设置或提交无权限的管理操作
- **THEN** 页面使用当前 URL locale 展示只读或失败反馈，且服务端权限边界不被前端翻译逻辑绕过
