"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { UserSidebar } from "@/components/user-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react"
import { Building2, UserPlus, Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { TeamStore } from "../../../../packages/api-client/src/team-store"
import { teamAPI, type TeamMember, type TeamRole } from "../../../../packages/api-client/src/team"
import { MemberFeeSettings } from "./member-fee-settings"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"
import { localeAuthPath } from "@/lib/locale-auth"
import { useTranslations } from "next-intl"

const labels:Record<TeamRole,string>={owner:"所有者",admin:"管理员",member:"成员"}
const roles:TeamRole[]=["owner","admin","member"]
function Verification({store}:{store:TeamStore}) {
 const state=useSyncExternalStore(store.subscribe,store.snapshot,store.snapshot)
 async function submit(event:FormEvent<HTMLFormElement>){event.preventDefault();const form=event.currentTarget;if(await store.verify(String(new FormData(form).get("currentPassword")??"")))form.reset()}
 return <form onSubmit={submit} className="space-y-3 rounded-lg border bg-muted/20 p-4"><p className="text-sm">验证当前账号密码后，在五分钟内再次提交管理操作。</p><label className="grid gap-2 text-sm">当前账号密码<Input type="password" name="currentPassword" autoComplete="current-password" required disabled={state.pending}/></label><Button type="submit" variant="outline" disabled={state.pending}>重新验证身份</Button></form>
}
export function TeamSettings({workspaceId, locale}:{workspaceId:string; locale?:string}){
 const t=useTranslations("workspace")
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
   <header className="flex flex-wrap items-center justify-between gap-3"><span className="flex items-center gap-2 text-sm"><Building2 className="size-4"/>{workspace?.name??"工作空间"}</span><a href={userAppPath(locale ?? "zh-CN")} className="text-sm underline">切换空间</a></header>
   <div className="flex flex-wrap items-center justify-between gap-4"><div><h1 className="text-3xl font-semibold tracking-tight">团队与访问</h1><p className="mt-2 text-muted-foreground">{workspace?`管理「${workspace.name}」的成员。`:"读取当前空间成员与权限。"}</p></div>{manager&&<Button disabled={state.pending} onClick={()=>setInviteOpen(true)}><UserPlus/>邀请成员</Button>}</div>
   {state.error&&<p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{state.error}</p>}
   {state.notice&&<p role="status" className="rounded-lg bg-muted p-4 text-sm">{state.notice}</p>}
   {!workspace?<section className="space-y-4 rounded-xl border p-6"><p className="text-sm text-muted-foreground">{state.pending?"正在读取团队信息…":"当前团队信息暂不可用，可重新读取或返回空间列表。"}</p><div className="flex gap-3">{state.authRequired?<a href={localeAuthPath(locale ?? "zh-CN", "login", userWorkspacePath(locale ?? "zh-CN", workspaceId, "settings/team"))} className="text-sm underline">前往登录</a>:<Button variant="outline" disabled={state.pending} onClick={()=>void store.load(workspaceId)}>重新读取</Button>}<a href={userAppPath(locale ?? "zh-CN")} className="text-sm underline">空间列表</a></div></section>:<>
    <nav aria-label="空间设置栏目" className="flex gap-6 border-b pb-3 text-sm"><a href={userWorkspacePath(locale ?? "zh-CN", workspaceId, "settings")}>空间列表</a><span aria-current="page" className="font-semibold text-primary">团队与访问</span></nav>
    {manager?<details className="rounded-lg border p-4"><summary className="cursor-pointer text-sm font-medium">管理操作身份验证</summary><div className="mt-4"><Verification store={store}/></div></details>:<p className="text-sm text-muted-foreground">你可以查看成员；邀请与成员管理由所有者或管理员处理。</p>}
    {workspace.role==="owner"&&feeMember&&<MemberFeeSettings key={`${workspaceId}:${feeMember.userId}`} workspaceId={workspaceId} member={feeMember} onClose={()=>setFeeMember(null)} verification={<Verification store={store}/>}/>}
    <section className="space-y-4 rounded-xl border p-5">
     <div className="flex flex-wrap items-center justify-between gap-4"><h2 className="text-lg font-semibold">成员列表</h2><Button variant="outline" disabled={state.pending} onClick={()=>void store.load(workspaceId,search)}>刷新列表</Button></div>
     <div className="flex flex-wrap items-center justify-between gap-4"><div className="flex gap-2" role="tablist" aria-label="成员状态"><Button role="tab" aria-selected={activeTab==="joined"} variant={activeTab==="joined"?"secondary":"ghost"} disabled={state.pending} onClick={()=>setTab("joined")}>已加入</Button>{manager&&<Button role="tab" aria-selected={activeTab==="pending"} variant={activeTab==="pending"?"secondary":"ghost"} disabled={state.pending} onClick={()=>setTab("pending")}>待接受</Button>}</div>{activeTab==="joined"&&<form className="flex gap-2" onSubmit={event=>{event.preventDefault();void store.load(workspaceId,search)}}><label className="sr-only" htmlFor="member-search">搜索成员</label><Input id="member-search" name="memberSearch" value={search} onValueChange={setSearch} placeholder="搜索昵称或邮箱" disabled={state.pending}/><Button type="submit" variant="outline" disabled={state.pending}><Search/>搜索</Button></form>}</div>
     <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead className="bg-muted/40"><tr><th className="p-3">成员</th><th className="p-3">角色</th><th className="p-3">状态</th><th className="p-3">操作</th></tr></thead><tbody>
      {activeTab==="joined"?state.members.map(member=><tr key={member.userId} className="border-b last:border-b-0"><td className="p-3"><div className="flex items-center gap-3"><span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 font-medium text-primary">{Array.from(member.nickname||member.email)[0]}</span><span><span className="block font-medium">{member.nickname||member.email}{member.userId===state.userId&&<span className="ml-2 text-xs text-muted-foreground">本人</span>}</span>{member.nickname&&<span className="block text-muted-foreground">{member.email}</span>}</span></div></td><td className="p-3">{manager&&grants(member.role)?<NativeSelect aria-label={`更改 ${member.email} 的角色`} value={member.role} disabled={state.pending} className="rounded-lg border bg-background p-2" onChange={event=>{const role=event.target.value as TeamRole;if(role!==member.role)setAction({member,role})}}>{roles.map(role=><option key={role} value={role} disabled={!grants(role)}>{labels[role]}</option>)}</NativeSelect>:labels[member.role]}</td><td className="p-3"><span className="rounded-full bg-muted px-2 py-1 text-xs">已加入</span></td><td className="p-3">{workspace.role==="owner"&&member.role==="member"&&<Button variant="outline" disabled={state.pending} onClick={()=>setFeeMember(member)}>费用上限</Button>}{manager&&grants(member.role)?<Button variant="ghost" disabled={state.pending} onClick={()=>setAction({member})}>移除</Button>:<span className="text-muted-foreground">—</span>}</td></tr>):state.invitations.map(invitation=><tr key={invitation.id} className="border-b last:border-b-0"><td className="p-3"><span className="block font-medium">{invitation.email}</span><span className="mt-1 block text-xs text-muted-foreground">有效至 {new Date(invitation.expiresAt).toLocaleString("zh-CN")}（本机时间）</span></td><td className="p-3">{labels[invitation.role]}</td><td className="p-3"><span className="rounded-full bg-primary/10 px-2 py-1 text-xs text-primary">{invitation.status==="pending"?"待接受":invitation.status==="expired"?"已过期":"已失效"}</span></td><td className="p-3">{grants(invitation.role)?<Button variant="ghost" disabled={state.pending} onClick={()=>void store.revoke(invitation.id)}>撤销</Button>:<span className="text-muted-foreground">由所有者管理</span>}</td></tr>)}
     </tbody></table></div>
     {(activeTab==="joined"?state.members.length===0:state.invitations.length===0)&&<p className="p-4 text-sm text-muted-foreground">{activeTab==="joined"?"没有匹配的成员。":"暂无待接受邀请。"}</p>}
     {activeTab==="joined"?state.memberCursor&&<Button variant="outline" disabled={state.pending} onClick={()=>void store.moreMembers()}>加载更多成员</Button>:state.inviteCursor&&<Button variant="outline" disabled={state.pending} onClick={()=>void store.moreInvitations()}>加载更多邀请</Button>}
    </section>
    <p className="text-sm leading-6 text-muted-foreground">邀请接受前不授予访问。管理员只能邀请和维护普通成员；空间必须至少保留一名所有者。</p>
   </>}
  </main>
  <dialog ref={inviteDialog} aria-labelledby="invite-member-title" onCancel={event=>{if(state.pending)event.preventDefault();else setInviteOpen(false)}} onClose={()=>setInviteOpen(false)} className="m-auto w-[min(92vw,460px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
   <h2 id="invite-member-title" className="text-xl font-semibold">邀请成员</h2><p className="text-sm text-muted-foreground">邀请七天有效，绑定收件邮箱；接受后才会加入当前空间。</p>
   {state.error&&<p role="alert" className="text-sm text-destructive">{state.error}</p>}{state.needsReauth&&<Verification store={store}/>}
   <form onSubmit={submitInvite} className="space-y-4"><label className="grid gap-2 text-sm">受邀邮箱<Input type="email" name="inviteEmail" value={email} onValueChange={setEmail} autoComplete="off" maxLength={254} disabled={state.pending} required autoFocus/></label><label className="grid gap-2 text-sm">授予角色<NativeSelect name="inviteRole" value={inviteRole} disabled={state.pending} onChange={event=>setInviteRole(event.target.value as TeamRole)}>{roles.map(role=><option key={role} value={role} disabled={!grants(role)}>{labels[role]}</option>)}</NativeSelect></label><div className="flex gap-3"><Button type="submit" disabled={state.pending}>提交邀请</Button><Button type="button" variant="outline" disabled={state.pending} onClick={()=>setInviteOpen(false)}>取消</Button></div></form>
  </dialog>
  <dialog ref={actionDialog} aria-labelledby="member-action-title" onCancel={event=>{if(state.pending)event.preventDefault();else setAction(null)}} onClose={()=>setAction(null)} className="m-auto w-[min(92vw,480px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
   <h2 id="member-action-title" className="text-xl font-semibold">{action?.role?"确认角色变更":"确认移除成员"}</h2><p className="text-sm leading-6">{action?.role?`将 ${action.member.email} 的角色变更为「${labels[action.role]}」。`:`将 ${action?.member.email??"该成员"} 移出当前空间。账号及空间资源保留。`}</p>{action?.role==="owner"&&<p className="text-sm text-muted-foreground">所有者可管理成员并确认费用，请核对授予对象。</p>}
   {state.error&&<p role="alert" className="text-sm text-destructive">{state.error}</p>}{state.needsReauth&&<Verification store={store}/>}
   <div className="flex gap-3"><Button disabled={state.pending} variant={action?.role?"default":"destructive"} onClick={()=>void confirmAction()}>{action?.role?"确认变更":"确认移除"}</Button><Button variant="outline" disabled={state.pending} onClick={()=>setAction(null)}>取消</Button></div>
  </dialog>
 </div>
}
