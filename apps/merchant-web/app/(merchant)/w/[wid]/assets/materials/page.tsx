import { MaterialsLibrary } from "@/components/assets/materials-library"
export const metadata = { title: "素材 · 店映 AI" }
export default async function Page({ params }: { params: Promise<{ wid: string }> }) {
  const { wid } = await params
  return <MaterialsLibrary key={wid} workspaceId={wid} />
}
