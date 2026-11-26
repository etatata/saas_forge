# themeable-frontend-system 实施证据

## 页面映射

- `PUB-001` 对应 `apps/web/app/[locale]/page.tsx`，由静态 landing template registry 解析已发布的 locale、主题和模板版本。
- `ADM-009` 对应 `apps/web/app/admin/(console)/design/page.tsx` 和 `apps/web/components/admin/site-design-console.tsx`，入口由后台 console navigation 的 `content.configure` 权限控制。

## 权限与审计

公开读取使用 `/api/v1/site-design` 的最小字段。后台写操作使用独立 AdminSession、CSRF、step-up、Idempotency-Key 和审计记录。预览响应带 `X-Robots-Tag: noindex` 与 `Cache-Control: private, no-store`。

## 回滚说明

构建期主题配置通过独立 Git commit 回滚。运行时站点设计配置通过同一 scope 的历史版本回滚，保留原版本和审计事件。公开首页、metadata、sitemap 和 `llms.txt` 共用已发布版本解析结果。

## 验证记录

- 主题注册表、可访问性和 landing preview 测试使用 Node 原生测试运行器通过。
- `apps/web` TypeScript 检查使用直接 `tsc` 通过。指定 `pnpm web:typecheck` 因本机 pnpm registry 签名环境失败，详见对应任务的门禁记录。
- content migration、domain lifecycle、User/Admin API 聚焦 Go 测试通过。

## 完整门禁记录

- `pnpm check` 在 2026-11-27 01:43:04–01:45:25（Asia/Shanghai）由子 agent 执行，基线为 `b42b86e`，因本机 pnpm 10.33.0 registry signature 校验失败而未进入脚本。
- 补充 `bash scripts/check.sh` 在 01:45:42–01:45:50 执行。SaaSForge 边界、OpenAPI、绝大多数 Go 测试和路由检查通过，`backend/internal/platformruntime/TestServeHTTPStopsWhenContextIsCanceled` 因当前沙箱禁止监听 `127.0.0.1:0` 失败。
- 该专项复验在 01:48:24–01:48:31 仍受同一监听权限限制。该失败属于环境限制，未修改实现绕过测试。
- 提权后由子 agent 于 2026-11-27 01:57:45–01:57:52 在同一变更基线运行 `bash scripts/check.sh`，退出状态 0，输出 `SaaSForge checks passed`。pnpm wrapper 仍因 registry signature 无法验证未执行，但等价工程门禁已在提权环境通过。
