# Page Plan

本文件维护页面与 UI 图稿、能力规范和实现任务的映射。页面行为、权限和验收以对应 spec 与 tasks 为准。图稿文件在需要时引用 `docs/design/` 中的主文件。

| ID | 端 | 路由 | 页面或组件 | 适用范围 |
| --- | --- | --- | --- | --- |
| PUB-001 | 用户端 | `/[locale]` | 公开首页与落地页 | internationalization、content-seo |
| PUB-002 | 用户端 | `/[locale]/pricing` | 计划与价格页 | subscription-payment、internationalization |
| PUB-003 | 用户端 | `/[locale]/blog` | 博客列表 | content-seo |
| PUB-004 | 用户端 | `/[locale]/blog/[slug]` | 博客文章 | content-seo、internationalization |
| PUB-005 | 用户端 | `/[locale]/pages/[slug]` | CMS 页面 | content-seo、internationalization |
| PUB-006 | 公开站 | `/llms.txt` | 已发布产品、文档与博客索引 | content-seo |
| PUB-007 | 公开站 | `/[locale]/docs` | 产品文档目录 | content-seo |
| PUB-008 | 公开站 | `/[locale]/docs/[slug]` | 产品文档正文 | content-seo、internationalization |
| AUTH-001 | 用户端 | `/[locale]/login` | 邮箱登录与 OAuth 入口 | identity-access |
| AUTH-002 | 用户端 | `/[locale]/register` | 邀请注册、邮箱验证与密码设置 | identity-access、notification-email |
| AUTH-003 | 用户端 | `/[locale]/magic-link` | 魔法链接请求与结果 | identity-access、notification-email |
| AUTH-004 | 用户端 | `/[locale]/oauth/callback` | OAuth 回调处理页 | identity-access |
| APP-001 | 用户端 | `/[locale]/app` | 用户控制台首页 | identity-access、platform-runtime |
| APP-002 | 用户端 | `/[locale]/app/billing` | 订阅、checkout、订单和发票 | subscription-payment |
| APP-003 | 用户端 | `/[locale]/app/credits` | credits 余额与账本 | credits-metering |
| APP-004 | 用户端 | `/[locale]/app/ai` | AI 能力目录与参数表单 | ai-catalog、ai-execution |
| APP-005 | 用户端 | `/[locale]/app/ai/runs` | AI 运行列表与详情 | ai-execution、credits-metering |
| ADM-001 | 后台 | `/admin/login` | 后台登录 | admin-console、identity-access |
| ADM-002 | 后台 | `/admin` | 运营概览与失败任务 | admin-console、platform-runtime |
| ADM-003 | 后台 | `/admin/ai/providers` | AI 供应商与路由 | admin-console、ai-catalog |
| ADM-004 | 后台 | `/admin/ai/capabilities` | 能力、模型和价格版本 | admin-console、ai-catalog |
| ADM-005 | 后台 | `/admin/billing` | 订阅、订单和退款 | admin-console、subscription-payment |
| ADM-006 | 后台 | `/admin/credits` | credits 调整与对账 | admin-console、credits-metering |
| ADM-007 | 后台 | `/admin/content` | 通用 CMS 页面审核、发布和 SEO | admin-console、content-seo |
| ADM-008 | 后台 | `/admin/audit` | 审计与操作详情 | admin-console、platform-runtime |
| ADM-009 | 后台内容运营 | `/admin/[locale]/blog` | 博客列表、创建与编辑 | content-seo、admin-console |
| ADM-010 | 后台内容运营 | `/admin/[locale]/docs` | 文档列表、目录排序、创建与编辑 | content-seo、admin-console |

内容编辑与发布交互图见 `docs/design/content-editor-workflow.html`，适用于 ADM-009、ADM-010 的共享编辑器、预览、审核、发布和转草稿确认流程。

## UI rules

- 用户端和后台端使用独立导航与权限门禁，共享基础 shadcn/ui 组件和主题 token。
- 页面必须从真实登录流程进入受保护区域，返回路径、空间边界和错误状态由对应能力规范验收。
- 页面计划只维护稳定标识、路由和范围，页面中的业务字段、错误码和状态机由 OpenSpec spec 维护。
