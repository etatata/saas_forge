# Tasks

## 1. 消息契约与失败测试

- [x] 1.1 为 `workspace` namespace 增加 `zh-CN` 与 `en-US` 的 key 集合、插值参数一致性和目标组件固定中文扫描的失败测试，运行对应前端测试确认当前基线按预期失败，并创建该任务独立 Git commit。
- [x] 1.2 为 `WorkspaceStore` 与 `TeamStore` 的错误、成功提示、鉴权和重试状态定义稳定消息描述测试，覆盖未知错误 code 和插值值，运行 `pnpm --filter web test -- workspace` 或仓库等价专项命令确认失败，并创建该任务独立 Git commit。

## 2. Store 状态消息边界

- [x] 2.1 修改 `WorkspaceStore` 使错误、成功提示、名称校验和未保存切换提示携带稳定 key 或 code，保留请求并发、幂等键、默认空间更新和权限行为，运行 `packages/api-client/test/workspace-store.test.ts` 通过，并创建该任务独立 Git commit。
- [x] 2.2 修改 `TeamStore` 使团队读取、邀请、角色、移除、撤销、重新验证和列表读取失败状态携带稳定 key 或 code，保留成员权限与重试行为，运行 `packages/api-client/test/team-store.test.ts` 通过，并创建该任务独立 Git commit。
- [x] 2.3 更新 Store 类型和现有引用，确认没有页面继续直接显示 Store 的本地化展示字符串，运行 `rg -n "state\\.(error|notice)|errorMessage" apps/web/components/workspaces packages/api-client/src` 和 TypeScript 检查通过，并创建该任务独立 Git commit。

## 3. 主工作空间设置页面

- [x] 3.1 将 `WorkspaceSettings` 的标题、空间切换、角色、空间列表、详情表单、创建空间和未保存修改对话框迁移到 `workspace` 消息 namespace，覆盖 `aria-label`、`sr-only`、表格标签和状态提示，运行两种 locale 的组件渲染测试通过，并创建该任务独立 Git commit。
- [x] 3.2 接入 Store 稳定消息描述的 locale 映射，覆盖加载、未登录、读取失败、保存失败、创建中、保存成功、重试和切换确认路径，运行英文页面无目标目录中文残留扫描和状态测试通过，并创建该任务独立 Git commit。
- [x] 3.3 保持 WDN-004 路由、默认空间更新、空间切换和当前输入保留行为，运行 `apps/web/test` 中相关路由与导航专项测试通过，并创建该任务独立 Git commit。

## 4. 关联工作空间组件

- [x] 4.1 将 `WorkspaceFiles` 的组件内双语常量迁移到消息 catalog，保持上传、预览、下载、删除、取消和存储错误行为，运行文件区两种 locale 测试通过，并创建该任务独立 Git commit。
- [x] 4.2 将 `RestrictionNotice` 和 `MemberFeeSettings` 的固定文案、错误、重新验证、重试、保存和关闭状态迁移到消息 catalog，运行受限空间和费用上限状态测试通过，并创建该任务独立 Git commit。
- [x] 4.3 将 `TeamSettings` 的邀请有效期改为显式使用当前 route locale 的 formatter，运行 `en-US` 与 `zh-CN` 日期格式测试通过，并创建该任务独立 Git commit。

## 5. 集成验收与证据

- [x] 5.1 运行工作空间组件消息完整性测试、Store 单元测试、TypeScript 检查和目标组件中文扫描，确认 `zh-CN` 与 `en-US` 的正常和异常状态均满足规范，并创建该任务独立 Git commit。
- [x] 5.2 使用真实登录流程验收 `/zh-CN/app/workspaces/{wid}/settings`、`/en-US/app/workspaces/{wid}/settings`、两种 locale 的 `/team` 和受限/权限不足状态，保存页面、locale、权限和错误状态证据，并创建该任务独立 Git commit。
- [ ] 5.3 在稳定最终基线上运行 `pnpm check`、`openspec validate localize-workspace-settings --strict` 和适用的前端构建检查，记录基线、环境、命令、起止时间和结果，并创建该任务独立 Git commit。

## Workflow follow-up

- 代码实现和门禁完成后，按仓库规则确认每个任务都有独立 Git commit。
- 变更完成后运行 `$openspec-archive-change` 归档，并保留 locale 渲染与验证证据。
