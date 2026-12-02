# Page Plan

| 稳定标识 | 所属端 | 路由 | 图稿文件 | 适用范围 |
| --- | --- | --- | --- | --- |
| `admin-content-blog-editor` | Admin Console | `/admin/[locale]/blog` | 无 | 博客编辑、语言选择、SEO 字段、预览、直接发布和归档 |
| `admin-content-docs-editor` | Admin Console | `/admin/[locale]/docs` | 无 | 产品文档编辑、语言选择、SEO 字段、预览、直接发布和归档 |

页面沿用现有 Admin Console 外壳和 shadcn/ui 基础组件。语言字段只控制当前内容记录的 locale，公开内容仍按 `(kind, locale, slug)` 独立访问。
