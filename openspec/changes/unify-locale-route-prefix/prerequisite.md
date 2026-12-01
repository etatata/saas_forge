# adopt-next-intl 前置条件

`adopt-next-intl` 已提供并通过验证的前置能力如下。

- `apps/web/i18n/routing.ts` 固定 `zh-CN`、`en-US`、`localePrefix: "always"` 和关闭隐式检测。
- `apps/web/i18n/navigation.ts` 提供 locale-aware `Link`、`redirect`、`usePathname`、`useRouter` 和 `getPathname`。
- `apps/web/i18n/request.ts` 按首段 locale 加载双语消息目录。
- 用户 locale layout 已接入 `NextIntlClientProvider`，Admin layout 已具备消息 Provider 过渡边界。

前置检查结果。

```text
pnpm exec tsc --noEmit                         pass
pnpm build --webpack                           pass
openspec validate adopt-next-intl --strict     pass
```

本变更继续保留 Admin Host、API audience、session、CSRF、MFA 和 step-up 边界，只迁移页面路径和相关页面上下文。
