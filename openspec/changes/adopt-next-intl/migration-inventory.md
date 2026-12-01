# Web 国际化迁移清单

本清单以 2026-12-01 工作区为基线，使用以下检索确认引用范围。

```text
rg -l 'lib/messages|@/lib/messages' apps/web --glob '*.{ts,tsx}'
rg -l 'resolveLocale|localeSwitchPath|adminLocalePath|useAdminCopy' apps/web --glob '*.{ts,tsx}'
rg -n 'toLocale|Intl\\.|format(Date|Number|Currency)' apps/web/app apps/web/components apps/web/lib --glob '*.{ts,tsx}'
```

| 领域 | 当前入口 | 迁移目标 | 保留边界 |
| --- | --- | --- | --- |
| 用户端固定文案 | 组件内中文、`lib/messages.ts` | `messages/{locale}.json` 的 `common`、`auth`、`userConsole`、`workspace`、`billing`、`notifications`、`errors` | 用户输入、AI 输出和 API 原始错误 code 不进入目录 |
| 个人账号页 | `components/account/personal-account.tsx` 内固定中文和禁用语言按钮 | `userConsole.account` 双语消息、现有 `LocaleSwitcher` 下拉和 `/[locale]/app/account` URL 切换 | 语言切换只改变 URL locale，不写入 profile `uiLocale`，资料、头像和会话行为保持不变 |
| 公开站点 | `site-config.ts`、公开页面固定文案 | `public` 和 `metadata` namespace | 结构化品牌、套餐和 SEO 配置继续由 `site-config.ts` 主责 |
| 用户端 locale | `lib/i18n.ts`、`locale-switcher*`、`locale-auth.ts` | `i18n/request.ts`、`i18n/routing.ts`、`i18n/navigation.ts` | `localeSwitchPath` 的认证参数 allowlist、`returnTo` 和 OAuth callback 规则继续保留 |
| 用户端格式化 | `lib/format.ts`、组件内 `Intl.*` | `next-intl` formatter 或统一封装 | 数值、日期、货币的原始值保持不变 |
| Admin 文案 | `admin-messages.ts` 及域 catalog、`AdminLocaleProvider` | `admin` namespace 兼容 Provider，完成后删除旧 catalog | `/admin/{locale}` URL、权限、CSRF、MFA、step-up 和 noindex 保留 |
| Admin locale | `admin-locale.ts`、`admin-language-switcher.tsx` | 继续由后台路径辅助函数维护 | Admin 不纳入用户端 routing middleware |

当前固定文案和格式化调用主要集中在 `apps/web/components/auth`、`apps/web/components/user-console`、`apps/web/components/workspaces`、`apps/web/components/billing`、`apps/web/components/notifications`、`apps/web/app/[locale]` 和 `apps/web/components/admin`。迁移按任务清单分阶段进行，每个阶段单独提交和验证。
