# 页面映射

| 标识 | 所属端与路由 | 已有入口与采纳范围 | 交互图稿 |
| --- | --- | --- | --- |
| FILE-01 | User `/[locale]/app/workspaces/[wid]/settings` | 从空间设置进入文件区。在当前成员空间选择附件、上传、查看进度和取消，从文件列表预览图片、播放视频、下载或删除。 | [空间文件](../../../docs/design/project-file-storage.html#files) |
| FILE-02 | Admin `/admin/[locale]/platform-config` | 从后台设置中的平台配置进入存储页签。按权限查看版本、探测与维护状态，操作原因随相应写请求提交，发布和回退遵守同一服务端检查。 | [存储切换](../../../docs/design/project-file-storage.html#admin) |

图稿采用现有表单、卡片和按钮层级，样例版本号、文案和数据用于表达交互。权限、排空、传输和数据完整性要求见[存储规范](specs/storage-backends/spec.md)。
