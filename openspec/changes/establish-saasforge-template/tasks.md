# Tasks

## 1. 基线清理与运行时骨架

- [x] 1.1 盘点当前仓库中与通用 SaaS 无关的业务模块、merchant 路由、专属 OpenAPI 契约、测试夹具和旧迁移，并完成外部 SaaS starter 的采用、改写、排除清单，输出删除清单并用 `rg` 验证引用范围
- [x] 1.2 创建删除前的可恢复 Git 提交，记录基线提交、工作区状态和删除清单，并验证提交只包含基线快照
- [x] 1.3 删除清单中的历史业务模块、入口、契约、测试夹具和旧迁移，更新构建引用并通过 `go list ./...` 与前端类型检查
- [x] 1.4 建立 `apps/web` 的 Next.js App Router、TypeScript、shadcn/ui 和 Tailwind CSS 4 基础目录，验证开发构建能够启动
- [x] 1.5 建立 User API、Admin API 和 Worker 的 Gin/Go 进程骨架，验证三个进程能够加载配置并返回健康检查
- [x] 1.6 建立模块注册与依赖组装入口，按 feature vertical 固定后端 feature 包、前端 feature 组件和 User/Admin/Worker transport 边界，验证没有跨 feature 深层依赖或新增全局 `backend/internal/application`
- [x] 1.7 建立 Docker Compose、环境变量样例、PostgreSQL 连接、River 客户端和 R2 客户端配置，验证空配置会安全失败且不会打印凭证

## 2. 数据库与平台任务

- [x] 2.1 创建 SaaSForge 空库迁移基线，覆盖用户、空间、会话、支付、credits、AI、通知、内容、后台和审计的核心表，验证临时空库全量迁移成功
- [x] 2.2 为核心表建立 sqlc schema、类型化查询和表主责说明，验证生成代码与迁移 schema 一致
- [x] 2.3 创建 River 任务类型、租约、幂等键、重试分类和失败记录模型，验证任务重启后能够恢复且永久失败可查询
- [x] 2.4 创建 R2 key 规则、上传意图、短期预签名 URL、完成校验、过期清理和备份/WAL 独立前缀，验证跨空间、过期、重复完成和元数据不匹配被拒绝且私有对象不会暴露 object key
- [x] 2.5 接入结构化日志、request ID、trace ID、指标和敏感字段脱敏，验证日志不包含 Cookie、密码、供应商密钥和完整外部响应
- [x] 2.6 为平台任务补充 clean-checkout 开发者 onboarding、运行与迁移指南，覆盖依赖、环境变量、启动顺序、测试命令和故障排查，并验证干净环境能够复现数据库检查和进程 smoke

## 3. 身份、空间与权限

- [x] 3.1 实现已投递 invitation 约束下的邮箱注册、邮箱验证、登录、密码重置和会话撤销，验证 token 哈希存储、单次消费、过期错误码、邮箱绑定和无邀请拒绝
- [x] 3.2 实现 Google 与 GitHub OAuth 的 HTTP 开始与回调、provider identity 持久化和账号绑定，验证 state、PKCE、回调白名单、一次性授权码校验和重复回调拒绝
- [x] 3.3 实现魔法链接的生产 identity service、HTTP 请求与消费、notification outbox 和会话建立，验证只保存 token 哈希、消费后失效、过期、重复消费和未知账号不泄露
- [x] 3.4 实现用户、空间成员、空间角色和后台角色模型，验证跨空间资源访问统一返回授权失败
- [x] 3.5 实现安全 Cookie、CSRF、step-up 认证和身份审计事件，验证撤销会话无法访问受保护 API
- [x] 3.6 发布完整身份 API OpenAPI 契约、生成 TypeScript Client 和认证测试，覆盖邀请注册、OAuth、魔法链接、邮箱验证、密码重置、CSRF、重新认证和退出登录，并验证 User API 与 Admin API 的会话受众隔离

## 4. 订阅、支付与 credits

- [x] 4.1 实现计划、价格版本、订阅、试用和周期变更用例，验证状态迁移和幂等键约束
- [x] 4.2 实现统一支付 provider 能力和 Stripe 适配器，覆盖订阅与一次性 checkout、订单、发票摘要和 provider 错误映射，验证金额/币种/价格版本、幂等键和重复 checkout 约束
- [x] 4.3 实现支付 webhook 验签、事件去重、原始摘要保存和事务内业务更新，验证重复 webhook 不重复授予权益
- [x] 4.4 实现 credits 账户和追加账本，验证余额可由账本重算且每条记录具备来源、幂等键和审计信息
- [x] 4.5 实现 AI 消耗预占、结算、释放、退款反向账本和人工调整，验证并发请求不会产生负余额
- [x] 4.6 发布支付与 credits OpenAPI 契约、迁移说明和聚焦测试，验证退款、重复事件和并发预占场景
- [x] 4.7 实现从支付 provider 重新拉取订阅状态的后台与 River 入口，验证状态漂移、旧远端状态、退款/拒付/人工冻结终态和审计记录
- [x] 4.8 更新 checkout、订阅状态查询和 reconciliation 的 OpenAPI 契约、TypeScript Client 与聚焦测试，验证重复请求返回同一结果

## 5. AI 能力与执行

- [x] 5.1 实现 AI 能力、模型、供应商、路由、输入约束和能力状态目录，验证能力只能引用已启用的模型与供应商
- [x] 5.2 实现能力价格版本、credits 预估、供应商成本快照和生效时间，验证运行记录保存当时的价格与成本
- [x] 5.3 实现 ProviderAdapter 接口和 OpenRouter 适配器，验证文本同步调用、错误分类和外部请求 ID 保存
- [x] 5.4 实现 Replicate 与 fal.ai 适配器，验证图像、音频和视频异步提交、取消和结果引用
- [x] 5.5 实现 AI 运行状态机、attempt、River 任务、webhook、轮询、重试和未知状态恢复，验证重复回调不会重复结算 credits
- [x] 5.6 实现 AI 输出的 R2 隔离、短期签名访问和结果保留策略，验证输出只对授权空间可见
- [x] 5.7 发布 AI 目录与运行 API 契约、供应商模拟器和集成测试，验证三家供应商可由后台路由切换

## 6. 邮件与国际化

- [x] 6.1 实现本地化邮件模板、模板版本和变量校验，覆盖欢迎、收据、密码重置、魔法链接、支付失败和 AI 通知
- [x] 6.2 实现事务邮件 outbox、River 投递任务、有限重试、投递回执和失败处置，验证重复任务不会重复发送业务邮件
- [x] 6.3 实现 `zh-CN` 与 `en-US` 的 `/[locale]` 路由、中间件和语言资源，验证非法 locale 回退到默认语言
- [x] 6.4 实现用户语言偏好、邮件语言解析、日期、数字和货币格式化，验证用户偏好在登录后优先于默认语言
- [x] 6.5 为邮件与国际化补充 API、前端和模板测试，验证两种语言下关键错误码、邮件主题和核心页面均有翻译

## 7. CMS、SEO 与用户端页面

- [x] 7.1 实现落地页、博客文章、草稿、审核、发布版本和本地化内容模型，验证草稿不会出现在公开路由
- [x] 7.2 实现 metadata、canonical、hreflang、JSON-LD、sitemap、robots、公开内容 prerender 和 `llms.txt`，验证发布版本、locale 链接、revalidation 和私有内容排除
- [x] 7.3 实现公开首页、定价、博客、文章、页面和认证页面，使用 page-plan.md 中的稳定页面标识接入导航
- [x] 7.4 实现用户控制台、订阅、credits、AI 能力和 AI 运行页面，验证真实登录流程、空间权限和返回路径
- [x] 7.5 使用 shadcn/ui 与 Tailwind CSS 4 完成响应式主题和可访问交互，验证键盘导航、错误状态和移动端布局
- [x] 7.6 发布内容与 SEO 指南并补充页面集成测试，验证公开页面、认证页面和受保护页面的缓存与权限边界
- [x] 7.7 实现产品文档与博客的独立内容类型、导航和索引边界，验证发布、sitemap、`llms.txt` 和公开 metadata 不发生跨类型污染

## 8. 管理后台

- [x] 8.1 实现独立 Admin API 会话、后台角色权限和后台审计，验证用户会话不能访问后台路由
- [x] 8.2 实现供应商配置、能力目录、路由切换和价格版本后台，验证密钥只保存引用或加密值且页面不回显完整密钥
- [x] 8.3 实现订阅、订单、退款、credits 调整和失败任务处置后台，验证每次运营操作都有原因和审计摘要
- [x] 8.4 实现内容审核、发布、下线和 SEO 校验后台，验证默认语言缺失时无法发布公开内容
- [x] 8.5 实现独立后台导航、权限感知菜单和关键操作确认，验证后台页面不接入用户端导航
- [x] 8.6 发布后台 API 契约、权限测试和运营手册，验证管理员可完成供应商切换、退款、credits 调整和内容发布

## 9. 集成验收

- [x] 9.1 运行迁移检查、契约生成检查、导入边界检查和各模块聚焦测试，验证失败项已关闭并记录证据
- [ ] 9.2 使用隔离 PostgreSQL、provider stub、邮件 outbox 和 R2 测试实现启动 PostgreSQL、User API、Admin API、Worker 和 Next.js，运行 Playwright 验证邀请注册、订阅 checkout、webhook、订阅状态重拉、credits、AI 运行、文件上传、公开 SEO 和后台处置的端到端链路
- [ ] 9.3 在稳定最终基线上运行一次 `pnpm check`，验证前端、后端、契约、文档和静态检查全部通过
- [x] 9.4 复核 page-plan.md、traceability.md、设计文档和任务状态，验证每个能力都有规范、实现入口、页面映射和验收证据，并确认 feature vertical、支付 provider/checkout/reconciliation、R2 预签名上传、prerender、`llms.txt`、Playwright、developer onboarding、外部参考实现边界和安全回归项已完成采用、改写、排除核对

## Workflow follow-up

- 评审并批准本变更后，按任务顺序执行，每个完成任务创建一个包含该任务改动的 Git commit。
- 所有任务完成并通过完整门禁后归档 OpenSpec 变更，并保留删除前快照提交、迁移检查和最终验证记录。
