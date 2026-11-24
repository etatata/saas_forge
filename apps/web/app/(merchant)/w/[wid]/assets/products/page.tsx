import { ProfileLibrary } from "@/components/assets/profile-library"
export const metadata = { title: "商品 · 店映 AI" }
export default async function Page({
  params,
}: {
  params: Promise<{ wid: string }>
}) {
  const { wid } = await params
  return <ProfileLibrary key={wid} workspaceId={wid} kind="product" />
}
