# Page Plan

本文件维护本变更涉及的页面与 UI 入口映射。页面行为、权限、模板选择和主题回退以对应 spec 与 tasks 为准，图稿文件沿用 `docs/design/` 中的主文件。

| ID | 端 | 路由 | 页面或组件 | 适用范围 |
| --- | --- | --- | --- | --- |
| PUB-001 | 用户端 | `/[locale]` | 公开首页与落地页模板宿主 | frontend-design-system、site-design-config、landing-template-registry、content-seo |
| ADM-009 | 后台 | `/admin/design` | 站点主题、落地页模板、locale、版本、预览和发布 | frontend-design-system、site-design-config、landing-template-registry、admin-console |

## Form control pilots

| 标识 | 端与入口 | 采用的交互 | 图稿 |
| --- | --- | --- | --- |
| ADM-010 | 后台导航 → 配置中心，`/admin/[locale]/platform-config` | 动作优先级、选择状态、只读与提交反馈 | [控件图稿](../../../docs/design/shared-form-controls.html) |
| ADM-FORM-SEARCH | 后台导航 → 用户，`/admin/[locale]/users` | 搜索框、查询和清除同排对齐 | [控件图稿](../../../docs/design/shared-form-controls.html) |

供应商配置业务范围及入口见[配置中心页面计划](../platform-configuration-center/page-plan.md)。

## UI rules

- `PUB-001` 只使用服务端解析出的已发布主题 key、模板 key 和 locale，未知或不可用配置必须回退默认值。
- `PUB-001` 的 metadata、prerender、sitemap 和 `llms.txt` 使用同一份已发布配置解析结果，预览和草稿不得进入公开索引。
- `ADM-009` 使用独立后台导航、AdminSession、权限、CSRF 和审计入口，不接入用户端导航。
- 主题控件只选择登记的 ThemeKey 和外观模式，模板控件只选择登记的 LandingTemplateKey，不接受任意 CSS、JSX 或组件入口。
- 用户端和后台端共享基础 shadcn/ui 组件与语义 token，业务页面不直接依赖主题实现细节。

控件盘点：公开注册已有共享 Input/Button，字段标签与校验关联由表单自行维护；用户端角色和空间选择使用原生 select；后台搜索按钮手写高度，配置 JSON、工单和目录筛选分别维护多行输入与选择样式。迁移保留语言导航链接、文件上传及复选框各自的原生行为。
