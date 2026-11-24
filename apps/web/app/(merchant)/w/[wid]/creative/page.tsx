import { CreativeWorkbench } from "@/components/creative/creative-workbench"
export const metadata = { title: "创作 · 店映 AI" }
export default async function Page({ params }: { params: Promise<{ wid: string }> }) { const { wid } = await params; return <CreativeWorkbench workspaceId={wid} /> }
