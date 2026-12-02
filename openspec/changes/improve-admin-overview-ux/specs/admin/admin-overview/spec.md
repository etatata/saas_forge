# Spec Delta

## Purpose

为 Admin 运营人员提供以任务和系统状态为中心的总览入口，使用户能够在一次进入后台时识别待处理事项、异常和最近工作，并通过权限安全地进入对应模块。

## ADDED Requirements

### Requirement: Admin overview prioritizes operational work

Admin 总览 SHALL 展示当前账号可见的待处理事项、异常状态、最近活动或系统健康摘要，并为存在问题的摘要提供可进入的处理路径。

#### Scenario: Overview has operational signals

- **WHEN** Admin 账号打开总览且存在可读取的运营数据
- **THEN** 页面显示至少一个状态、计数、最近活动或待处理摘要，并提供对应模块入口

#### Scenario: Overview has no pending work

- **WHEN** Admin 账号打开总览且所有可读取的运营摘要为空
- **THEN** 页面显示明确的空状态，并保留进入业务模块的导航

### Requirement: Admin overview respects permissions and service states

总览 SHALL 只展示当前 Admin 权限允许访问的摘要和入口，并分别表达加载中、服务不可用、权限不足和读取失败状态。

#### Scenario: Permission-filtered overview

- **WHEN** Admin 账号缺少某个业务域的读取权限
- **THEN** 页面不展示该业务域的敏感计数、活动数据或可操作入口

#### Scenario: Overview data is unavailable

- **WHEN** 某个摘要接口加载失败、服务不可用或返回权限错误
- **THEN** 页面保留其他可用摘要，显示可理解的状态说明和重试或进入模块的恢复动作

### Requirement: Navigation has one discoverable primary entry

Admin 总览和侧栏 SHALL 避免重复呈现完整模块目录，用户 SHALL 能从一个主要导航入口访问权限允许的模块，并能识别当前模块和返回总览的路径。

#### Scenario: Desktop navigation

- **WHEN** Admin 账号在宽屏打开总览或业务模块
- **THEN** 侧栏和总览形成互补层级，当前模块有明确状态，完整模块列表不会在两个区域无差别重复

#### Scenario: Keyboard navigation

- **WHEN** 用户使用键盘浏览 Admin 总览和导航
- **THEN** 焦点顺序可预测，所有入口有可访问名称，并能回到总览或关闭当前导航层

### Requirement: Admin overview supports responsive navigation

Admin 总览 SHALL 在窄屏、平板和宽屏保持可用，窄屏导航 SHALL 不依赖固定高度的内部滚动列表完成主要导航。

#### Scenario: Narrow viewport navigation

- **WHEN** 用户在窄屏或 coarse pointer 设备打开 Admin 页面
- **THEN** 导航通过折叠、抽屉或等价的单层交互呈现，主要操作触控区域满足项目的最小尺寸约束

#### Scenario: Wide viewport overview

- **WHEN** 用户在宽屏打开 Admin 总览
- **THEN** 摘要、待办和模块入口形成稳定的栅格和层级，页面不产生无意的横向滚动

### Requirement: Admin overview preserves locale and theme semantics

总览的可见文案、状态、链接和辅助说明 SHALL 在 `zh-CN` 与 `en-US` 保持结构一致，并使用现有语义主题 token 支持亮色、暗色、品牌主题和 reduced-motion。

#### Scenario: Localized overview

- **WHEN** 用户在 `zh-CN` 或 `en-US` 访问总览
- **THEN** 页面标题、分组、状态、错误、空状态和操作文案使用当前 locale，链接保留当前 Admin locale

#### Scenario: Theme and motion variants

- **WHEN** 用户切换亮色、暗色、品牌主题或启用 reduced-motion
- **THEN** 文本、边框、焦点环、禁用状态和状态反馈仍可读，状态变化不依赖强制动画
