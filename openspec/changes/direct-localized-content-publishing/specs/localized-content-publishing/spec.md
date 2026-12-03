# Spec Delta

## Purpose

为博客和产品文档提供按语言维护的单版本内容编辑、SEO metadata 和直接发布能力，让每种语言可以独立上线并被公开页面和搜索索引正确消费。

## ADDED Requirements

### Requirement: Localized content fields

博客和产品文档后台 MUST 显式提供语言、slug、标题和正文输入。语言 MUST 仅允许 `zh-CN` 或 `en-US`，内容 MUST 按内容类型、语言和 slug 唯一维护当前记录。

#### Scenario: Select content locale

- **WHEN** 操作者选择 `zh-CN` 或 `en-US`
- **THEN** 编辑器保存和发布所选语言的内容，并保留相同 slug 下其他语言的内容

#### Scenario: Reject invalid locale

- **WHEN** 请求使用不支持的语言
- **THEN** 系统拒绝请求并保留现有内容

### Requirement: Direct localized publishing

博客和产品文档 MUST 支持单语言直接发布。直接发布 MUST 在同一事务中写入当前内容、设置公开状态、更新时间和发布审计，不得要求审核或另一语言同时存在。

#### Scenario: Publish one locale

- **WHEN** 持有 `content.publish` 的后台操作者提交完整的语言、slug、标题、正文和 SEO 内容
- **THEN** 所选语言立即成为公开内容，其他语言的状态和内容保持不变

#### Scenario: Replace published content

- **WHEN** 操作者使用相同内容类型、语言和 slug 再次直接发布
- **THEN** 系统原子替换当前公开记录，公开 URL 保持不变且不创建可恢复的历史正文

#### Scenario: Publish without permission

- **WHEN** 当前后台会话不持有 `content.publish`
- **THEN** 系统拒绝直接发布，不写入内容或审计

### Requirement: Direct publishing security and audit

直接发布和归档 MUST 使用现有后台来源校验、CSRF、会话和权限检查。直接发布 MUST NOT 要求高危操作的新鲜会话，归档 MUST 要求新鲜的管理员 MFA 验证。成功或失败的发布操作 MUST 记录操作者、内容类型、语言、slug、结果和时间，审计 MUST 不包含正文、密码、令牌或供应商密钥。

#### Scenario: Direct publish does not require fresh reauthentication

- **WHEN** 持有 `content.publish` 的后台操作者使用通过来源和 CSRF 校验的有效会话提交完整内容，且会话没有新鲜的高危操作验证
- **THEN** 系统完成直接发布并写入发布审计，不返回重新验证要求

#### Scenario: Archive requires fresh reauthentication

- **WHEN** 操作者归档内容时的后台会话未在规定时间内完成管理员 MFA 重新验证
- **THEN** 系统拒绝归档并返回重新验证要求，内容保持原状态

#### Scenario: Publish audit is recorded

- **WHEN** 直接发布事务成功提交
- **THEN** 系统写入对应的发布审计事实并返回成功结果

### Requirement: SEO metadata fields

博客和产品文档 MUST 支持 SEO 标题、SEO 描述、Open Graph 标题、Open Graph 描述和 Open Graph 图片。缺省值 MUST 按内容标题、SEO 描述和站点默认图片稳定回退。

#### Scenario: Render localized SEO metadata

- **WHEN** 公开页面读取已发布内容
- **THEN** 页面使用当前语言的 SEO 标题和描述，并输出对应语言的 canonical、hreflang 和 Open Graph metadata

#### Scenario: Render structured data

- **WHEN** 公开博客或产品文档详情页读取已发布内容
- **THEN** 页面输出与内容类型和当前语言匹配的 JSON-LD，且不暴露草稿或私有字段

#### Scenario: Reject unsafe image reference

- **WHEN** SEO 图片字段引用未授权或无法验证的对象
- **THEN** 系统拒绝该发布请求或使用受控默认图片，不能把未验证对象写入公开 metadata

### Requirement: Archive and public indexing

博客和产品文档的下线操作 MUST 将当前语言记录归档。归档内容 MUST 从公开列表、详情、sitemap 和 `llms.txt` 中排除，重新直接发布后恢复其公开入口。

#### Scenario: Archive one locale

- **WHEN** 操作者归档某一语言的已发布内容
- **THEN** 该语言公开详情和索引入口失效，另一语言内容继续可访问

#### Scenario: Republish archived content

- **WHEN** 操作者提交同一语言和 slug 的完整内容并直接发布
- **THEN** 归档记录恢复为当前公开记录，公开 metadata 与索引内容同步更新

### Requirement: Removed editorial actions

博客和产品文档后台 MUST 不再提供保存草稿、提交审核、批准内容、转为草稿和发布双语版本操作。旧审核状态数据可以继续保存用于兼容读取，但 MUST NOT 作为直接发布条件。

#### Scenario: Direct publishing editor actions

- **WHEN** 操作者打开博客或产品文档编辑器
- **THEN** 页面显示语言、slug、内容和 SEO 字段，并提供预览、直接发布和归档操作

#### Scenario: Missing counterpart locale

- **WHEN** 某个 slug 只有一种语言已发布
- **THEN** 已发布语言保持可访问，系统不因另一语言缺失而阻止发布或返回错误
