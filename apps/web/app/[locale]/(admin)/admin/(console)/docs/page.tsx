import { ContentEditor } from "@/components/admin/content-editor"
export default async function AdminDocsPage({params}:{params:Promise<{locale:string}>}){const {locale}=await params;return <ContentEditor locale={locale} kind="documentation"/>}
