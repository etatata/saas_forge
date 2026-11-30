# Page Plan

本文件维护本变更涉及的页面与 UI 入口映射。页面行为、权限、版本发布和审计以对应 spec 与 tasks 为准。

| ID | 端 | 路由 | 页面或组件 | 适用范围 | 图稿 |
| --- | --- | --- | --- | --- | --- |
| ADM-010 | 后台 | `/admin/[locale]/platform-config` | 平台配置中心，按 namespace 管理 storage、mail、oauth、platform 和 AI 供应商连接 | platform-config-lifecycle、storage-backends、mail-provider-config、oauth-provider-config | [AI 表单](../../../docs/design/ai-provider-configuration.html) |
| ADM-I18N-010 | 后台 | `/admin/[locale]/providers` | AI 供应商状态总览与配置入口 | platform-config-lifecycle、ai-catalog | [供应商总览](../../../docs/design/ai-provider-configuration.html) |

## UI rules

- `ADM-010` 只使用独立 AdminSession、`platform-config.read` 和 `platform-config.configure` 权限，并遵守真实 CSRF、step-up 和幂等发布规则。
- `ADM-010` 的凭据字段只支持写入和脱敏展示，历史版本、探测结果和审计摘要不得显示明文 secret。
- `ADM-010` 按 namespace 独立展示当前版本、草稿、探测状态、发布、回退和配置来源，不把启动引导配置作为可编辑字段。
- `ADM-010` 接入后台独立导航，不接入用户端导航。

- AI 供应商分组使用下拉框切换三家供应商，展示只写密钥表单、配置来源、最近验证、草稿与历史。总览入口携带所选供应商，保留 locale 和返回总览路径。
