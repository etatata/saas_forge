# 直接发布本地化内容验证

## 范围

本记录覆盖博客 `blog_post` 和产品文档 `documentation`。每个 `(kind, locale, slug)` 只有一个当前记录，`zh-CN` 和 `en-US` 可以分别发布和归档。落地页继续使用原有编辑流程。

## 聚焦验证

```text
GOCACHE=/tmp/saasforge-content-go-cache go test ./internal/content ./internal/content/store ./internal/httpapi/admin ./internal/httpapi/user
node --experimental-strip-types --test apps/web/test/admin-content-editor.test.ts apps/web/test/public-content-integration.test.ts
node scripts/bundle-openapi.mjs --check
node_modules/.bin/openapi-typescript contracts/openapi/openapi.yaml -o packages/api-client/src/schema.d.ts --check
```

验证覆盖直接发布 upsert、同 slug 替换、双语言独立保留、归档隔离、SEO 回退、受控图片引用、Admin 权限与 MFA step-up、旧入口 410、公开 API 过滤、sitemap、`llms.txt`、后台语言选择和双语表单文案。

## 已知运行条件

- `pnpm contracts:generate` 和 `pnpm contracts:check` 在当前执行环境受到 pnpm 签名校验限制，因此使用等价的本地 bundle、lint、类型生成和 `--check` 命令完成契约验证。
- 真实浏览器登录、生产邮件和外部对象存储未纳入本次本地聚焦验证。
