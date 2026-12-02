"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { UserSidebar } from "@/components/user-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react"
import { Building2, UserPlus, Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { TeamStore } from "../../../../packages/api-client/src/team-store"
import { teamAPI, type TeamMember, type TeamRole } from "../../../../packages/api-client/src/team"
import type { UiMessage } from "../../../../packages/api-client/src/ui-message"
import { MemberFeeSettings } from "./member-fee-settings"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"
import { localeAuthPath } from "@/lib/locale-auth"
import { useFormatter, useTranslations } from "next-intl"

const labels:Record<TeamRole,string>={owner:"roles.owner",admin:"roles.admin",member:"roles.member"}
const roles:TeamRole[]=["owner","admin","member"]
function Verification({store}:{store:TeamStore}) {
 const state=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot)
 async function submit(event:FormEvent<HTMLFormElement>){event.preventDefault();const form=event.currentTarget;if(await store.verify(String(new FormData(form).get("currentPassword")??"")))form.reset()}
 const t=useTranslations("workspace")
 const messageText=(message:UiMessage|null)=>message?t(message.key as never,message.values as never):""
 return <form onSubmit={submit} className="space-y-3 rounded-lg border bg-muted/20 p-4"><p className="text-sm">{t("verificationHint")}</p><label className="grid gap-2 text-sm">{t("currentPassword")}<Input type="password" name="currentPassword" autoComplete="current-password" required disabled={state.pending}/></label><Button type="submit" variant="outline" disabled={state.pending}>{t("verifyIdentity")}</Button></form>
}
export function TeamSettings({workspaceId, locale}:{workspaceId:string; locale?:string}){
 const t=useTranslations("workspace")
 const format=useFormatter()
 const messageText=(message:UiMessage|null)=>message?t(message.key as never,message.values as never):""
 const [store]=useState(()=>new TeamStore(teamAPI))
 const state=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot)
 const [tab,setTab]=useState<"joined"|"pending">("joined")
 const [search,setSearch]=useState("")
 const [inviteOpen,setInviteOpen]=useState(false)
 const [email,setEmail]=useState("")
 const [inviteRole,setInviteRole]=useState<TeamRole>("member")
 const [action,setAction]=useState<{member:TeamMember,role?:TeamRole}|null>(null)
 const [feeMember,setFeeMember]=useState<TeamMember|null>(null)
 const inviteDialog=useRef<HTMLDialogElement>(null)
 const actionDialog=useRef<HTMLDialogElement>(null)
 useEffect(()=>{void store.load(workspaceId);return()=>store.dispose()},[store,workspaceId])
 useEffect(()=>{if(inviteOpen&&!inviteDialog.current?.open)inviteDialog.current?.showModal();else if(!inviteOpen&&inviteDialog.current?.open)inviteDialog.current?.close()},[inviteOpen])
 useEffect(()=>{if(action&&!actionDialog.current?.open)actionDialog.current?.showModal();else if(!action&&actionDialog.current?.open)actionDialog.current?.close()},[action])
 const workspace=state.workspace
 const manager=workspace?.role==="owner"||workspace?.role==="admin"
 const activeTab=manager?tab:"joined"
 const grants=(role:TeamRole)=>workspace?.role==="owner"||(workspace?.role==="admin"&&role==="member")
 async function submitInvite(event:FormEvent<HTMLFormElement>){event.preventDefault();if(await store.invite(email,inviteRole)){setInviteOpen(false);setEmail("");setInviteRole("member");setTab("pending")}}
 async function confirmAction(){if(!action)return;const ok=action.role?await store.changeRole(action.member,action.role):await store.remove(action.member);if(ok)setAction(null)}
 return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
  <UserSidebar locale={locale} workspaceId={workspace?.id} section="team" />
  <main className="min-w-0 space-y-7 p-6 lg:p-10">
   <header className="flex flex-wrap items-center justify-between gap-3"><span className="flex items-center gap-2 text-sm"><Building2 className="size-4"/>{workspace?.name??t("workspace")}</span><a href={userAppPath(locale ?? "zh-CN")} className="text-sm underline">{t("switchWorkspace")}</a></header>
   <div className="flex flex-wrap items-center justify-between gap-4"><div><h1 className="text-3xl font-semibold tracking-tight">{t("teamTitle")}</h1><p className="mt-2 text-muted-foreground">{workspace?t("manageMembers", { name: workspace.name }):t("loadMembersHint")}</p></div>{manager&&<Button disabled={state.pending} onClick={()=>setInviteOpen(true)}><UserPlus/>{t("inviteMember")}</Button>}</div>
   {state.error&&<p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{messageText(state.error)}</p>}
   {state.notice&&<p role="status" className="rounded-lg bg-muted p-4 text-sm">{messageText(state.notice)}</p>}
   {!workspace?<section className="space-y-4 rounded-xl border p-6"><p className="text-sm text-muted-foreground">{state.pending?t("loadingTeam"):t("teamUnavailable")}</p><div className="flex gap-3">{state.authRequired?<a href={localeAuthPath(locale ?? "zh-CN", "login", userWorkspacePath(locale ?? "zh-CN", workspaceId, "settings/team"))} className="text-sm underline">{t("goToLogin")}</a>:<Button variant="outline" disabled={state.pending} onClick={()=>void store.load(workspaceId)}>{t("reload")}</Button>}<a href={userAppPath(locale ?? "zh-CN")} className="text-sm underline">{t("workspaceList")}</a></div></section>:<>
    <nav aria-label={t("settingsNav")} className="flex gap-6 border-b pb-3 text-sm"><a href={userWorkspacePath(locale ?? "zh-CN", workspaceId, "settings")}>{t("workspaceList")}</a><span aria-current="page" className="font-semibold text-primary">{t("teamTitle")}</span></nav>
    {manager?<details className="rounded-lg border p-4"><summary className="cursor-pointer text-sm font-medium">{t("verifyManagement")}</summary><div className="mt-4"><Verification store={store}/></div></details>:<p className="text-sm text-muted-foreground">{t("memberReadOnly")}</p>}
    {workspace.role==="owner"&&feeMember&&<MemberFeeSettings key={`${workspaceId}:${feeMember.userId}`} workspaceId={workspaceId} member={feeMember} onClose={()=>setFeeMember(null)} verification={<Verification store={store}/>}/>}
    <section className="space-y-4 rounded-xl border p-5">
     <div className="flex flex-wrap items-center justify-between gap-4"><h2 className="text-lg font-semibold">{t("memberList")}</h2><Button variant="outline" disabled={state.pending} onClick={()=>void store.load(workspaceId,search)}>{t("refreshList")}</Button></div>
     <div className="flex flex-wrap items-center justify-between gap-4"><div className="flex gap-2" role="tablist" aria-label={t("memberStatus")}><Button role="tab" aria-selected={activeTab==="joined"} variant={activeTab==="joined"?"secondary":"ghost"} disabled={state.pending} onClick={()=>setTab("joined")}>{t("joined")}</Button>{manager&&<Button role="tab" aria-selected={activeTab==="pending"} variant={activeTab==="pending"?"secondary":"ghost"} disabled={state.pending} onClick={()=>setTab("pending")}>{t("pending")}</Button>}</div>{activeTab==="joined"&&<form className="flex gap-2" onSubmit={event=>{event.preventDefault();void store.load(workspaceId,search)}}><label className="sr-only" htmlFor="member-search">{t("searchMembers")}</label><Input id="member-search" name="memberSearch" value={search} onValueChange={setSearch} placeholder={t("searchPlaceholder")} disabled={state.pending}/><Button type="submit" variant="outline" disabled={state.pending}><Search/>{t("search")}</Button></form>}</div>
     <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead className="bg-muted/40"><tr><th className="p-3">{t("member")}</th><th className="p-3">{t("role")}</th><th className="p-3">{t("status")}</th><th className="p-3">{t("actions")}</th></tr></thead><tbody>
      {activeTab==="joined"?state.members.map(member=><tr key={member.userId} className="border-b last:border-b-0"><td className="p-3"><div className="flex items-center gap-3"><span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 font-medium text-primary">{Array.from(member.nickname||member.email)[0]}</span><span><span className="block font-medium">{member.nickname||member.email}{member.userId===state.userId&&<span className="ml-2 text-xs text-muted-foreground">{t("self")}</span>}</span>{member.nickname&&<span className="block text-muted-foreground">{member.email}</span>}</span></div></td><td className="p-3">{manager&&grants(member.role)?<NativeSelect aria-label={t("changeRole", { email: member.email })} value={member.role} disabled={state.pending} className="rounded-lg border bg-background p-2" onChange={event=>{const role=event.target.value as TeamRole;if(role!==member.role)setAction({member,role})}}>{roles.map(role=><option key={role} value={role} disabled={!grants(role)}>{t(labels[role])}</option>)}</NativeSelect>:t(labels[member.role])}</td><td className="p-3"><span className="rounded-full bg-muted px-2 py-1 text-xs">{t("joined")}</span></td><td className="p-3">{workspace.role==="owner"&&member.role==="member"&&<Button variant="outline" disabled={state.pending} onClick={()=>setFeeMember(member)}>{t("feeLimit")}</Button>}{manager&&grants(member.role)?<Button variant="ghost" disabled={state.pending} onClick={()=>setAction({member})}>{t("remove")}</Button>:<span className="text-muted-foreground">—</span>}</td></tr>):state.invitations.map(invitation=><tr key={invitation.id} className="border-b last:border-b-0"><td className="p-3"><span className="block font-medium">{invitation.email}</span><span className="mt-1 block text-xs text-muted-foreground">{t("expiresAt", { date: format.dateTime(new Date(invitation.expiresAt), { dateStyle: "medium", timeStyle: "short" }) })}</span></td><td className="p-3">{t(labels[invitation.role])}</td><td className="p-3"><span className="rounded-full bg-primary/10 px-2 py-1 text-xs text-primary">{t(`invitationStatus.${invitation.status}`)}</span></td><td className="p-3">{grants(invitation.role)?<Button variant="ghost" disabled={state.pending} onClick={()=>void store.revoke(invitation.id)}>{t("revoke")}</Button>:<span className="text-muted-foreground">{t("ownerManaged")}</span>}</td></tr>)}
     </tbody></table></div>
     {(activeTab==="joined"?state.members.length===0:state.invitations.length===0)&&<p className="p-4 text-sm text-muted-foreground">{activeTab==="joined"?t("noMembers"):t("noInvitations")}</p>}
     {activeTab==="joined"?state.memberCursor&&<Button variant="outline" disabled={state.pending} onClick={()=>void store.moreMembers()}>{t("loadMoreMembers")}</Button>:state.inviteCursor&&<Button variant="outline" disabled={state.pending} onClick={()=>void store.moreInvitations()}>{t("loadMoreInvitations")}</Button>}
    </section>
    <p className="text-sm leading-6 text-muted-foreground">{t("memberPolicy")}</p>
   </>}
  </main>
  <dialog ref={inviteDialog} aria-labelledby="invite-member-title" onCancel={event=>{if(state.pending)event.preventDefault();else setInviteOpen(false)}} onClose={()=>setInviteOpen(false)} className="m-auto w-[min(92vw,460px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
   <h2 id="invite-member-title" className="text-xl font-semibold">{t("inviteMember")}</h2><p className="text-sm text-muted-foreground">{t("inviteHint")}</p>
   {state.error&&<p role="alert" className="text-sm text-destructive">{messageText(state.error)}</p>}{state.needsReauth&&<Verification store={store}/>} 
   <form onSubmit={submitInvite} className="space-y-4"><label className="grid gap-2 text-sm">{t("inviteEmail")}<Input type="email" name="inviteEmail" value={email} onValueChange={setEmail} autoComplete="off" maxLength={254} disabled={state.pending} required autoFocus/></label><label className="grid gap-2 text-sm">{t("grantRole")}<NativeSelect name="inviteRole" value={inviteRole} disabled={state.pending} onChange={event=>setInviteRole(event.target.value as TeamRole)}>{roles.map(role=><option key={role} value={role} disabled={!grants(role)}>{t(labels[role])}</option>)}</NativeSelect></label><div className="flex gap-3"><Button type="submit" disabled={state.pending}>{t("submitInvite")}</Button><Button type="button" variant="outline" disabled={state.pending} onClick={()=>setInviteOpen(false)}>{t("cancel")}</Button></div></form>
  </dialog>
  <dialog ref={actionDialog} aria-labelledby="member-action-title" onCancel={event=>{if(state.pending)event.preventDefault();else setAction(null)}} onClose={()=>setAction(null)} className="m-auto w-[min(92vw,480px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
   <h2 id="member-action-title" className="text-xl font-semibold">{action?.role?t("confirmRoleChange"):t("confirmRemove")}</h2><p className="text-sm leading-6">{action?.role?t("changeRoleConfirm", { email: action.member.email, role: t(labels[action.role]) }):t("removeConfirm", { email: action?.member.email??t("member") })}</p>{action?.role==="owner"&&<p className="text-sm text-muted-foreground">{t("ownerPolicy")}</p>}
   {state.error&&<p role="alert" className="text-sm text-destructive">{messageText(state.error)}</p>}{state.needsReauth&&<Verification store={store}/>} 
   <div className="flex gap-3"><Button disabled={state.pending} variant={action?.role?"default":"destructive"} onClick={()=>void confirmAction()}>{action?.role?t("confirmChange"):t("confirmRemove")}</Button><Button variant="outline" disabled={state.pending} onClick={()=>setAction(null)}>{t("cancel")}</Button></div>
  </dialog>
 </div>
}
