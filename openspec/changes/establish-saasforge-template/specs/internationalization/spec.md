# Spec Delta

## Purpose

为 SaaSForge 提供面向全球市场的语言和区域基础，使用户端、后台、邮件、价格和公开内容能够按 locale 一致呈现。

## ADDED Requirements

### Requirement: Locale routing

公开页面和用户端页面 SHALL 使用 `/[locale]` 路由，首版支持 `zh-CN` 和 `en-US`。不支持的 locale MUST 使用受控回退或返回可识别错误。

#### Scenario: User opens English page

- **WHEN** 用户访问 `/en-US` 下的公开或用户页面
- **THEN** 系统加载英文语言资源并生成英文页面 metadata

#### Scenario: Unsupported locale

- **WHEN** 用户访问未启用的 locale
- **THEN** 系统回退到默认 locale 或返回明确的路由错误

### Requirement: Locale preference

系统 SHALL 按用户或空间语言偏好、请求头和站点默认值的优先级选择 locale。偏好变更 MUST 只影响后续可本地化展示。

#### Scenario: User preference overrides header

- **WHEN** 用户偏好为 `zh-CN` 且请求头为 `en-US`
- **THEN** 系统使用 `zh-CN` 生成页面和事务邮件

#### Scenario: No preference is set

- **WHEN** 用户没有保存语言偏好
- **THEN** 系统按请求头匹配已启用语言，否则使用站点默认语言

### Requirement: Localized product data

计划名称、能力描述、邮件模板和 CMS 内容 SHALL 支持本地化字段。缺少指定语言时系统 MUST 记录回退并使用默认语言内容。博客和产品文档的公开详情按语言提供，仅展示该语言已发布的正文；未发布的语言地址返回 404。

#### Scenario: Localized plan is displayed

- **WHEN** 用户查看已发布计划且存在当前 locale 的名称和说明
- **THEN** 系统展示当前 locale 的文案并保留同一价格和权益事实

#### Scenario: Missing translation

- **WHEN** 计划缺少当前 locale 的说明
- **THEN** 系统展示默认语言说明并标记内容回退状态

### Requirement: Regional formatting

系统 SHALL 根据 locale、时区和订单币种格式化日期、时间、数字和金额。格式化结果 MUST 由服务器提供的事实数据生成。

#### Scenario: Currency display

- **WHEN** 用户查看带币种的计划价格
- **THEN** 系统按当前语言和订单币种显示金额格式，不修改订单金额

#### Scenario: Original content language

- **WHEN** 用户提交 prompt、文件名或 AI 输出
- **THEN** 系统保留原文并保存内容语言标识
