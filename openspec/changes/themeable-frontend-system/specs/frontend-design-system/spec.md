# Spec Delta

## Purpose

为 SaaSForge 提供可验证、可回滚且按 workspace 隔离的前端设计系统配置，使构建期 preset 与运行时品牌主题共同使用同一套语义 token，并保持明暗模式、字体、图标、可访问性和安全边界一致。

## ADDED Requirements

### Requirement: Design system manifest

系统 SHALL 维护带版本的设计系统清单，清单包含 preset、字体、图标、语义 token、圆角和可用外观模式，并在发布前验证字段完整性。

#### Scenario: Valid manifest is published

- **WHEN** 有权限的管理员提交包含已登记 preset、字体、图标和完整语义 token 的设计系统清单
- **THEN** 系统保存新版本、记录生效时间和操作者，并使该版本可供指定环境读取

#### Scenario: Invalid manifest is rejected

- **WHEN** 管理员提交未知 preset、缺少必需 token 或不支持的字体和图标
- **THEN** 系统拒绝发布，返回字段级错误且不改变当前生效版本

### Requirement: Semantic token contract

系统 SHALL 为背景、前景、卡片、弹层、主色、次色、弱化色、强调色、破坏性操作、边框、输入框、焦点环、图表和侧栏提供稳定的语义 token，并为每个启用外观模式提供对应值。

#### Scenario: Component consumes a published token

- **WHEN** 页面在任一已启用主题下渲染按钮、表单、导航或反馈状态
- **THEN** 组件读取当前主题的语义 token，并在切换主题后保持相同的语义角色

#### Scenario: Token is missing for a mode

- **WHEN** 设计系统清单缺少某个启用外观模式的必需 token
- **THEN** 系统拒绝该版本发布，并保留上一版可用 token

### Requirement: Runtime appearance selection

客户端 SHALL 支持 `light`、`dark` 和 `system` 外观选择，并支持从已发布白名单中选择品牌主题。外观选择与品牌主题选择 MUST 相互独立且可恢复到默认值。

#### Scenario: User switches appearance

- **WHEN** 用户选择 light、dark 或 system
- **THEN** 当前页面立即使用对应语义 token，刷新后仍保留该用户的选择

#### Scenario: Brand theme is unavailable

- **WHEN** 客户端请求未发布、已撤销或未知的品牌主题 key
- **THEN** 系统使用当前环境的默认品牌主题并记录可诊断的回退事件

### Requirement: Workspace theme isolation

主题配置 SHALL 按环境、workspace、locale 和版本隔离。用户端读取主题时 MUST 经过当前会话和 workspace 权限校验，缓存键 MUST 包含能够区分配置边界的标识。

#### Scenario: Member reads workspace theme

- **WHEN** workspace 成员访问公开或用户端页面
- **THEN** 系统只返回该 workspace 在当前环境和 locale 下已发布的主题配置

#### Scenario: Cross-workspace theme is requested

- **WHEN** 用户尝试读取其他 workspace 的主题 key、版本或配置内容
- **THEN** 系统拒绝请求且不泄露主题值、版本信息或未发布状态

### Requirement: Safe theme values

主题配置 SHALL 只允许已登记的 token、字体、图标和模式值。系统 MUST 拒绝任意 CSS、脚本、组件源码和未登记资源 URL，并在服务端渲染与客户端应用时使用同一份已验证配置。

#### Scenario: Arbitrary CSS is submitted

- **WHEN** 管理员在主题配置中提交 CSS 片段、脚本内容或外部资源 URL
- **THEN** 系统拒绝该配置且不把提交内容写入页面、日志或审计摘要

#### Scenario: Server and client resolve the same version

- **WHEN** 页面先由服务端渲染，再由客户端完成 hydration
- **THEN** 两端使用相同的主题版本和语义 token，页面不会因主题版本差异发生可见闪烁或 hydration 错误

### Requirement: Accessible theme output

已发布主题 SHALL 通过对比度、焦点可见性、禁用状态和 reduced-motion 规则的自动校验。无法满足最低可访问性约束的主题 MUST 不能发布。

#### Scenario: Theme passes accessibility checks

- **WHEN** 主题的文本、交互控件和焦点状态满足项目规定的对比度与键盘可见性约束
- **THEN** 系统允许主题进入待发布状态并在支持的页面中可用

#### Scenario: Theme fails accessibility checks

- **WHEN** 主题的前景与背景组合或焦点状态不满足最低约束
- **THEN** 系统拒绝发布并指出失败的语义 token 组合

### Requirement: Theme change audit and rollback

主题发布、撤销和回滚 SHALL 记录操作者、workspace、版本、原因、结果和幂等键，并支持恢复到最近一个可用版本。

#### Scenario: Theme is rolled back

- **WHEN** 有权限的管理员回滚到已验证的历史主题版本
- **THEN** 系统生成新的生效记录，用户端读取回滚后的版本且不修改历史记录

#### Scenario: Duplicate publish is retried

- **WHEN** 同一幂等键的主题发布请求被重复提交
- **THEN** 系统返回原发布结果且不生成重复版本或重复审计事件

### Requirement: Button hierarchy and selection

同一操作组 SHALL 最多突出一个推进当前步骤的动作。主要动作用主题 primary 实色，辅助动作用 outline，轻量操作可用 ghost，破坏性操作 MUST 使用 destructive 并写明后果。默认浅色主题下，主要按钮呈黄色、描边按钮使用白色背景，切换主题时两者跟随语义 token。

#### Scenario: A configuration draft advances to publication

- **WHEN** 管理员依次编辑、验证并准备发布供应商配置
- **THEN** 当前步骤分别突出保存、验证、发布；同组取消或返回保持等高。分类和供应商选中态使用中性背景、下划线或勾选，并向辅助技术暴露当前项。

### Requirement: Control sizes and touch targets

共享 Button SHALL 按场景提供以下尺寸，单位为 CSS px。同一操作组的主次按钮 MUST 等高，文字按钮宽度随本地化文案调整，纯图标按钮提供可访问名称。

| 场景 | 档位或点击区域 |
| --- | --- |
| 空间受限的桌面工具栏 | xs，24 |
| 表格行内操作及紧凑分页 | sm，28 |
| 常规表单底部与弹窗操作 | default，32 |
| 独立的大按钮 | lg，36 |
| 与单行输入框、选择框同排 | field，40 |
| 触屏高频操作 | 实际可点击区域至少 44 × 44 |

#### Scenario: Desktop search controls align

- **WHEN** 搜索框与查询、清除按钮同排显示
- **THEN** 三者高度均为 40 CSS px，切换语言后按钮标签完整可读，空间不足时允许换行。

#### Scenario: A touch user activates an icon button

- **WHEN** 用户在触屏布局操作高频的展开或关闭按钮
- **THEN** 实测可点击宽高均至少 44 CSS px，相邻目标可独立触发。

### Requirement: Accessible shared form controls

公开站点、用户端和后台 SHALL 复用项目 shadcn/ui 控件及其共享字段布局。字段 MUST 提供关联标签、可辨认的焦点及禁用状态，必填和错误使用可读文字。表单选择支持键盘操作，提交值沿用既有业务契约。

#### Scenario: A user selects a form value or changes language

- **WHEN** 用户用键盘选择表单选项并提交
- **THEN** 表单以原字段名提交所选业务值，显示语言不改变值。语言菜单中的选项保留各自的导航地址与当前语言标识。

#### Scenario: Validation fails or a request is pending

- **WHEN** 用户提交含无效字段的表单
- **THEN** 首个无效字段获得焦点，读屏可读到其错误及说明。通过校验后显示提交中状态并避免重复请求；服务端失败时操作区显示可感知的错误，保留可重试的字段值。
