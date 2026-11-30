## Why

用户端页头与后台分别并排显示语言链接，在窄屏上占用导航空间。使用显示当前语言的下拉按钮，用户可以在相同位置找到和选择语言。

## What Changes

- 用户端页头、后台登录表单和后台侧栏共用下拉交互。
- 当前项可识别；支持键盘、触屏、关闭和焦点恢复。只有一个可选语言时隐藏入口。

## Capabilities

### New Capabilities

- `internationalization/language-dropdown`：用户端和后台语言选择控件。

## Impact

涉及 Web 展示组件、渲染测试和浏览器验收。目标地址继续由两端既有路由策略生成。
