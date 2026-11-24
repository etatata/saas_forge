import { CharacterLibrary } from "@/components/assets/character-library"
export const metadata = { title: "角色 · 店映 AI" }
export default async function Page({
  params,
}: {
  params: Promise<{ wid: string }>
}) {
  const { wid } = await params
  return <CharacterLibrary key={wid} workspaceId={wid} />
}
