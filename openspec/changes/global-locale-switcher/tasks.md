# Tasks

## 1. URL 转换与查询参数

- [x] 1.1 为 locale 首段替换、动态路径、重复查询参数、认证 token、安全 `returnTo`、locale 前缀改写、外部地址和非法目标 locale 编写失败优先的单元测试，确认新增断言在实现前按预期失败，并为本任务创建 Git commit
- [x] 1.2 实现纯 URL 转换和查询参数策略，复用现有 locale 校验与内部路径安全规则，运行 locale 路由单元测试确认通过，并为本任务创建 Git commit

## 2. 全局语言切换入口

- [x] 2.1 为客户端语言切换器编写渲染测试，覆盖已启用语言、当前语言 `aria-current`、本地化辅助标签、单语言配置、认证 token、普通页面查询参数和 OAuth callback 边界，确认新增断言在实现前按预期失败，并为本任务创建 Git commit
- [x] 2.2 实现客户端 `LocaleSwitcher`，在 `app/[locale]/layout.tsx` 的 Header 中以 `Suspense` 接入，复用按钮视觉 token 并保持移动端键盘可达，运行组件和 locale 路由测试确认通过，并为本任务创建 Git commit

## 3. 服务端文档语言

- [x] 3.1 为 locale 请求头解析、无 locale 路由默认值和根布局 HTML `lang` 编写失败优先的测试，确认英文和中文路径的初始文档语言断言在实现前按预期失败，并为本任务创建 Git commit
- [x] 3.2 在 `proxy.ts` 注入可信的 locale 请求头，并让根布局使用请求 locale 设置 HTML `lang`，运行 proxy、根布局和类型检查确认通过，并为本任务创建 Git commit

## 4. 集成验收

- [x] 4.1 增加公开首页、定价、博客动态路径、登录、注册邀请、魔法链接、用户控制台和工作空间页面的两种 locale 切换 smoke 验证，确认受保护页面继续使用目标 locale 的会话和权限校验，并为本任务创建 Git commit
- [x] 4.2 在最终工作区运行受影响测试、lint、typecheck 和 `pnpm check`，记录基线、命令、起止时间、退出状态和失败项，确认所有场景通过后为本任务创建 Git commit
