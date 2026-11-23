import type { Metadata } from "next"
import { TeamSettings } from "@/components/workspaces/team-settings"
export const metadata: Metadata = { title: "团队与访问 · 店映 AI" }
export default async function Page({params}:{params:Promise<{wid:string}>}){const {wid}=await params;return <TeamSettings key={wid} workspaceId={wid}/>}
