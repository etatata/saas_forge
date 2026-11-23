import { ProjectList } from "@/components/creative/project-list"
export const metadata = { title: "项目 · 店映 AI" }
export default async function Page({ params }: { params: Promise<{ wid: string }> }) { const { wid } = await params; return <ProjectList workspaceId={wid} /> }
