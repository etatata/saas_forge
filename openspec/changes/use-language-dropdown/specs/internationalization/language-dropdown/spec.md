## ADDED Requirements

### Requirement: Language disclosure
语言切换入口 SHALL 使用显示当前语言自称的按钮，并提供可访问的展开状态。

#### Scenario: Choose a language
- **WHEN** 用户展开按钮
- **THEN** 列表显示启用的语言和当前项标识，选择另一项按既有路由策略进入对应页面，选择当前项只关闭列表

#### Scenario: Keyboard and touch
- **WHEN** 用户用 Enter 或空格开启、Tab 浏览并按 Escape
- **THEN** 列表关闭且焦点回到按钮；点击控件外部也会关闭，在 320px 窄屏上选项可见

#### Scenario: Restricted language choices
- **WHEN** 用户端只有一个可选语言，或正在处理 OAuth 回调
- **THEN** 隐藏切换控件

#### Scenario: Keep navigation context
- **WHEN** 已登录用户或管理员通过菜单切换语言
- **THEN** 保留当前资源、允许的查询参数和本端会话；魔法链接切换只消费一次
