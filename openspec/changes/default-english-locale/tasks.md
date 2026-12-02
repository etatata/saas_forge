# Tasks

## 1. 默认 locale 配置与用户端回退

- [x] 1.1 为共享默认 locale、next-intl routing、消息请求配置、非法 locale、文档语言和用户端路径辅助函数增加失败测试，验证当前 `zh-CN` fallback 在预期场景中暴露出来。
- [x] 1.2 建立单一 `defaultLocale = "en-US"` 配置来源，接入 routing、request config、通用 locale 解析、文档 `lang`、site config locale fallback 和 landing template locale 解析，并通过 locale 与消息加载测试。
- [x] 1.3 将用户端 legacy auth path、用户会话边界和登录回跳的缺省目标切换到 `/en-US`，保留显式 locale、token、`returnTo` 和查询参数 allowlist，并通过认证路径与 session boundary 测试。

## 2. Admin 默认入口与兼容跳转

- [x] 2.1 为 Admin Host 根路径、无 locale 旧路径、Admin locale 辅助函数和 Admin 会话登录回跳增加失败测试，验证默认目标应为 `/en-US/admin`。
- [x] 2.2 将 `adminDefaultLocale` 接入共享英文默认值，更新 Admin legacy redirect、Admin metadata fallback 和 Admin boundary 登录路径，验证显式 `/zh-CN/admin/**` 与 `/en-US/admin/**` 行为保持独立。
- [x] 2.3 检查并更新 Admin 认证、语言切换和 `returnTo` 测试，验证外部地址、非法路径和未允许参数仍被拒绝或过滤，并通过目标文件 lint 和类型检查。

## 3. 公开站点与 API 默认值

- [x] 3.1 为公开站点设计解析、站点设计客户端缺省参数和 User API 省略或非法 locale 的行为增加失败测试，验证当前默认中文路径会被捕获。
- [x] 3.2 将 default site config、site design、public content locale fallback 和 `readPublicSiteDesign` 缺省参数切换到 `en-US`，通过公开站点、metadata、canonical 和站点设计读取测试。
- [x] 3.3 修改 OpenAPI 源契约中公开 `site-design` locale 参数的默认值，运行 `pnpm contracts:generate` 和 `pnpm contracts:check`，验证 bundle、生成 schema 和 API client 与源契约一致。
- [x] 3.4 核对 profile `uiLocale`、历史 profile、邮件通知、CMS 内容和用户生成内容仍沿用既有语言契约，通过契约测试和后端相关测试确认没有隐式迁移。

## 4. 集成验收与交付门禁

- [x] 4.1 运行用户端 locale、认证回跳、Admin locale、surface、metadata、site-design 和 API client 聚焦测试，验证所有显式 locale 与默认回退场景通过。
- [x] 4.2 使用真实用户 Host 和 Admin Host 验收 `/`、`/login`、`/app`、`/admin`、非法 locale、`/zh-CN/**` 和 `/en-US/**`，记录重定向、HTML `lang`、消息语言、metadata、query 参数和返回路径证据。
- [ ] 4.3 在聚焦检查通过后运行 `pnpm check`，记录基线、环境、起止时间、退出状态和失败项，修复失败后先局部复验再更新任务状态。

## Workflow follow-up

- 评审并确认所有规划产物后，运行 `$openspec-apply-change` 或 `/openspec-apply-change` 开始实现。
- 每个实现任务完成后创建只包含该任务改动的 Git commit，再勾选对应任务。
- 实现、验证和证据完成后，单独执行 `$openspec-archive-change` 或 `/openspec-archive-change`。
