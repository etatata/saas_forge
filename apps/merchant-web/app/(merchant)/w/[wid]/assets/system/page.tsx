import { SystemLibrary } from "@/components/assets/system-library"
export const metadata = { title: "系统资料 · 店映 AI" }
export default async function Page({
  params,
}: {
  params: Promise<{ wid: string }>
}) {
  const { wid } = await params
  return <SystemLibrary key={wid} workspaceId={wid} />
}
