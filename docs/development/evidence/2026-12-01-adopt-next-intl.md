# adopt-next-intl 验证证据

## 范围

本记录覆盖用户端、公开站点和 Admin 的 `next-intl` 运行时接入。用户端和公开站点已迁移到请求级消息目录，Admin 已接入兼容 Provider。Admin 业务域固定文案仍按 `adopt-next-intl` 的 4.3、4.4 任务继续迁移。

## 自动化验证

以下命令在当前工作区基线通过。

```text
node --experimental-strip-types --test apps/web/test/*.test.ts
pnpm exec tsc --noEmit
pnpm build --webpack
bash scripts/check.sh
openspec validate adopt-next-intl --strict
```

结果如下。

- Web 测试通过 156 项。
- TypeScript 检查通过。
- Webpack 生产构建通过，生成 99/99 页面。
- `scripts/check.sh` 通过，包含后端测试、Web 测试、边界检查和契约检查。
- OpenSpec 严格校验通过。

`pnpm check` 的包装命令受当前环境 Corepack pnpm 签名校验阻塞，无法验证 `pnpm@10.33.0` 的 npm registry 签名。等价的 `bash scripts/check.sh` 已在同一基线通过。OpenAPI 检查保留仓库已有的健康端点 4XX 响应警告和文件路径歧义警告。

## 浏览器验收

本地开发服务使用 `127.0.0.1:3000` 启动，并通过本地 Admin Host 验证以下页面。

- `/zh-CN/login` 显示中文用户登录页。
- `/en-US/login` 显示英文用户登录页，导航、表单标签和反馈无中文残留。
- `/zh-CN/app` 与 `/en-US/app` 均进入用户会话检查边界，英文页面显示英文访问提示。
- `/admin/zh-CN/login` 显示中文后台登录页。
- `/admin/en-US/login` 显示英文后台登录页。
- `/admin/zh-CN` 显示中文后台概览和导航。
- `/admin/en-US` 显示英文后台概览和导航。

当前本地没有可用的普通用户登录密码，因此未能从真实登录流程进入 `/zh-CN/app/workspaces/{id}/ai` 和 `/en-US/app/workspaces/{id}/ai`。Admin 两种 locale 的根路径使用现有本地后台会话完成了验收。

## 未完成任务

- 4.3 尚未完成 Admin auth、shell、navigation、console-kit 和业务域固定文案的全面迁移。
- 4.4 尚未删除旧 Admin catalog 和 Provider。
- 5.3 尚未完成普通用户 workspace AI 深链接的真实登录验收。
- 5.4 的严格 `pnpm check` 因环境签名校验阻塞，已用通过的 `bash scripts/check.sh` 保存替代证据。
