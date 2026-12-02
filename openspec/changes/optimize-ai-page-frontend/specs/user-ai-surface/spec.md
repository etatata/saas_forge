# Spec Delta

## Purpose

为工作区 AI 目录与运行记录页面建立稳定的加载、主题和响应式交互契约，使用户在切换 workspace、语言、外观模式和视口尺寸时获得一致且可操作的页面体验。

## ADDED Requirements

### Requirement: Stable page data loading

AI 页面 SHALL 在查询范围、workspace 或分页游标变化时只提交当前有效请求，并在请求结束后保留与当前查询匹配的数据状态。

#### Scenario: Workspace changes during a request

- **WHEN** 用户在上一次目录请求完成前切换到另一个 workspace
- **THEN** 页面取消或忽略旧请求的结果，只显示新 workspace 的加载或数据状态

#### Scenario: Retry repeats the current query

- **WHEN** 用户在错误状态点击重试
- **THEN** 页面重新请求当前 workspace 的首个分页，且不会叠加并发的重复请求

### Requirement: Client-side internal navigation

AI 页面内部导航 SHALL 保留 locale、workspace 和目标路径，并在同一应用上下文中完成切换，不因普通菜单或分页链接触发整页文档加载。

#### Scenario: User moves between workspace surfaces

- **WHEN** 用户从 AI 页面进入同一 locale 下的其他工作区页面
- **THEN** 地址、目标 workspace 和当前会话范围正确更新，页面完成客户端切换

#### Scenario: Navigation is interrupted

- **WHEN** 页面导航被 beforeNavigate 或浏览器返回操作中断
- **THEN** 当前页面保持可用，且不会提交被取消导航对应的旧状态更新

### Requirement: Semantic theme roles

AI 页面 SHALL 使用已登记的语义主题角色表达背景、前景、卡片、边框、弱化文本、焦点、错误和禁用状态，不得依赖只在单一外观模式下可读的硬编码颜色。

#### Scenario: Light and dark themes are switched

- **WHEN** 用户在 AI 目录、运行记录或侧边栏之间切换 light、dark 或 system 外观
- **THEN** 页面所有内容和控件保持可读，状态颜色继续表达相同语义角色

#### Scenario: Brand theme is applied

- **WHEN** 页面加载已发布的品牌主题
- **THEN** AI 页面只消费已登记的语义 token，未知主题回退后的页面结构和交互仍然可用

### Requirement: Theme-safe interactive states

AI 页面中的链接、分页、重试和图标操作 SHALL 为 hover、focus-visible、active、disabled 和错误状态提供可辨认反馈，并遵守 reduced-motion 设置。

#### Scenario: Keyboard focus reaches a control

- **WHEN** 用户使用键盘移动到菜单、分页或重试控件
- **THEN** 当前控件显示清晰焦点状态，焦点顺序与页面阅读顺序一致

#### Scenario: Reduced motion is enabled

- **WHEN** 用户或系统启用 reduced-motion
- **THEN** 页面不依赖必须播放的动画传达加载、错误或导航状态

### Requirement: Responsive workspace layout

AI 页面 SHALL 在窄屏、宽屏和触屏视口中保持内容边界清晰，页面本身不得产生无意的横向滚动。能力卡片、侧边栏和主内容区 SHALL 根据可用宽度调整排列与间距。

#### Scenario: Narrow viewport renders the catalog

- **WHEN** 页面在宽度小于 640 CSS px 的视口中打开
- **THEN** 能力卡片单列显示，标题、版本、工作流和能力文本可换行，主内容不超出视口

#### Scenario: Wide viewport renders the catalog

- **WHEN** 页面在宽度至少 768 CSS px 的视口中打开
- **THEN** 侧边栏与主内容区分栏显示，卡片使用多列布局且主内容保持可读的最大宽度

#### Scenario: Long values are displayed

- **WHEN** 能力编码、运行 ID、provider 或状态包含长字符串
- **THEN** 文本在卡片或表格单元格内换行、截断或通过容器滚动呈现，不撑破页面布局

### Requirement: Contained table overflow

运行记录表格 SHALL 将必要的横向滚动限制在表格容器内，并保持表头、行内容和分页控件在触屏设备上可操作。

#### Scenario: Runs table exceeds viewport width

- **WHEN** 运行记录列宽总和超过当前视口宽度
- **THEN** 只有表格容器出现横向滚动，页面和侧边栏保持在视口边界内

### Requirement: Touch and keyboard target sizing

AI 页面中的高频导航、分页、重试和图标操作 SHALL 提供至少 44 × 44 CSS px 的触屏点击区域，并支持键盘激活和可访问名称。

#### Scenario: Touch user activates pagination

- **WHEN** 用户在 coarse pointer 设备上点击分页或重试控件
- **THEN** 控件可独立点击且实际可点击区域至少为 44 × 44 CSS px

#### Scenario: Icon control has no visible text

- **WHEN** 页面显示没有文字标签的图标操作
- **THEN** 控件提供可读的 accessible name，并能通过键盘触发相同动作
