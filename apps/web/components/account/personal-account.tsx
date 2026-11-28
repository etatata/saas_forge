"use client"

import { MerchantSidebar } from "@/components/merchant-sidebar"
import {useEffect,useRef,useState,type FormEvent} from "react"
import Image from "next/image"
import {UserRound,ShieldCheck,ImagePlus} from "lucide-react"
import {Button} from "@/components/ui/button"
import {Input} from "@/components/ui/input"
import {AuthPanel} from "@/components/auth/auth-panel"
import {AuthError} from "../../../../packages/api-client/src/auth"
import {getPersonalProfile,savePersonalProfile,uploadPersonalAvatar,type PersonalProfile} from "../../../../packages/api-client/src/profile"
import { userAppPath } from "@/lib/user-surface"
import { localeAuthPath } from "@/lib/locale-auth"

export function PersonalAccount({ locale }: { locale?: string } = {}){
 const [profile,setProfile]=useState<PersonalProfile|null>(null)
 const [nickname,setNickname]=useState("")
 const [file,setFile]=useState<File|null>(null)
 const [pending,setPending]=useState(true)
 const [error,setError]=useState("")
 const [notice,setNotice]=useState("")
 const fileInput=useRef<HTMLInputElement>(null)
 const generation=useRef(0)
 useEffect(()=>{
  const controller=new AbortController();let active=true
  getPersonalProfile(controller.signal).then(p=>{if(active){setProfile(p);setNickname(p.nickname)}}).catch(reason=>{if(active)setError(reason instanceof AuthError?reason.message:"个人资料暂不可用，请重试。")}).finally(()=>{if(active)setPending(false)})
  return()=>{active=false;controller.abort()}
 },[])
 useEffect(()=>{const cancel=()=>{generation.current++};return cancel},[])
 async function perform(action:"save"|"avatar"|"refresh"){
  if(pending)return
  const current=++generation.current;setPending(true);setError("");setNotice("")
  try{
   let p:PersonalProfile
   if(action==="refresh")p=await getPersonalProfile()
   else if(action==="save"){
    if(!profile)return
    p=await savePersonalProfile({nickname,uiLocale:"zh-CN",expectedRevision:profile.revision})
   }else{
    if(!profile||!file)return
    if(!["image/png","image/jpeg"].includes(file.type)||file.size>5*1024*1024){setError("请选择不超过 5 MiB 的 JPEG 或 PNG 图片。");return}
    p=await uploadPersonalAvatar(file,profile.revision)
   }
   if(current!==generation.current)return
   setProfile(p)
   if(action==="save"){setNickname(p.nickname);setNotice("个人资料已保存。")}else if(action==="avatar"){setFile(null);if(fileInput.current)fileInput.current.value="";setNotice("头像已验证并更新。")}else if(!profile){setNickname(p.nickname);setNotice("个人资料已读取。")}else setNotice("已读取最新修订，昵称输入与待上传文件保留，请核对后再保存。")
  }catch(reason){if(current!==generation.current)return;setError(reason instanceof AuthError?reason.message:"连接失败，输入与所选文件已保留，请重试。");if(reason instanceof AuthError&&reason.code==="UNAUTHENTICATED")window.location.replace(locale ? localeAuthPath(locale,"login",window.location.pathname) : "/login")}
  finally{if(current===generation.current)setPending(false)}
 }
 function save(event:FormEvent<HTMLFormElement>){event.preventDefault();void perform("save")}
 return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
   <MerchantSidebar locale={locale} section="account" />
  <main className="min-w-0 space-y-7 p-6 lg:p-10">
   <header className="flex flex-wrap items-center justify-between gap-3"><span className="text-sm text-muted-foreground">{profile?.email??"个人账号"}</span><a href={locale ? userAppPath(locale) : "/spaces"} className="text-sm underline">返回工作空间</a></header>
   <div><h1 className="text-3xl font-semibold tracking-tight">个人账号</h1><p className="mt-2 text-muted-foreground">管理个人资料与登录偏好。</p></div>
   {error&&<p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{error}</p>}
   {notice&&<p role="status" className="rounded-lg bg-muted p-4 text-sm">{notice}</p>}
   {!profile?<section className="space-y-4 rounded-xl border p-6"><p className="text-sm text-muted-foreground">{pending?"正在读取个人资料…":"当前资料暂不可用。"}</p><Button variant="outline" disabled={pending} onClick={()=>void perform("refresh")}>重新读取</Button></section>:<>
    <section className="space-y-6 rounded-xl border p-6"><h2 className="text-xl font-semibold">个人资料</h2><div className="grid items-start gap-7 lg:grid-cols-[240px_1fr]">
     <div className="space-y-4"><div className="flex items-center gap-4">{profile.avatarVersion?<Image src={`/api/v1/auth/profile/avatar/${encodeURIComponent(profile.avatarVersion)}`} unoptimized referrerPolicy="origin" width={80} height={80} alt="当前账号头像" className="size-20 rounded-full object-cover"/>:<span className="grid size-20 place-items-center rounded-full bg-primary/10 text-3xl text-primary"><UserRound className="size-9"/></span>}<ImagePlus className="size-5 text-muted-foreground"/></div>
      <label className="grid gap-2 text-sm">更换头像<input ref={fileInput} type="file" name="avatar" accept="image/png,image/jpeg" disabled={pending||!profile.avatarUploadEnabled} className="w-full rounded-lg border p-2 text-xs file:mr-2" onChange={event=>{setFile(event.currentTarget.files?.[0]??null);setNotice("")}}/></label>
      <p className="text-xs leading-5 text-muted-foreground">{profile.avatarUploadEnabled?"JPEG / PNG，最大 5 MiB、单边 4096 像素；服务端居中裁剪为正方形。":"头像上传未配置，暂不可用。"}</p>
      <Button variant="outline" disabled={pending||!file||!profile.avatarUploadEnabled} onClick={()=>void perform("avatar")}>上传并更新头像</Button>
     </div>
     <form onSubmit={save} className="space-y-4"><label className="grid gap-2 text-sm">昵称<Input name="nickname" value={nickname} onValueChange={setNickname} maxLength={160} disabled={pending} autoComplete="nickname"/></label><p className="text-xs text-muted-foreground">去除首尾空白后最多 80 字，可留空；当前 {Array.from(nickname.trim()).length} 字。</p><div className="flex flex-wrap gap-3"><Button type="submit" disabled={pending||nickname===profile.nickname||Array.from(nickname.trim()).length>80}>保存资料</Button><Button type="button" variant="outline" disabled={pending} onClick={()=>void perform("refresh")}>刷新资料并保留输入</Button></div></form>
    </div></section>
    <section className="space-y-6 rounded-xl border p-6"><h2 className="flex items-center gap-2 text-xl font-semibold"><ShieldCheck className="size-5"/>安全与语言</h2><div className="space-y-4 border-b pb-6"><h3 className="text-sm font-medium">登录密码</h3><p className="text-sm text-muted-foreground">修改时验证当前密码，成功后退出全部用户会话。</p><details><summary className="cursor-pointer text-sm underline">账号安全与修改密码</summary><div className="mt-5 max-w-md"><AuthPanel domain="merchant" locale={locale}/></div></details></div><div className="flex flex-wrap items-center justify-between gap-4"><span className="text-sm font-medium">界面语言</span><div className="flex gap-2"><Button variant="secondary" disabled aria-pressed>✓ 简体中文</Button><Button variant="outline" disabled title="英文界面尚未开放">English · 未开放</Button></div></div></section>
   </>}
  </main>
 </div>
}
