"use client"
import {useEffect,useState,useSyncExternalStore,type ReactNode} from "react"
import {flushSync} from "react-dom"
import {usePathname} from "next/navigation"
import {Button} from "@/components/ui/button"
import {SessionBoundary} from "../../../../packages/api-client/src/session-boundary"
import {teamAPI} from "../../../../packages/api-client/src/team"
import {onSessionChange} from "../../../../packages/api-client/src/session-events"
import {alignBrowserActionRecovery,clearBrowserActionRecovery} from "../../../../packages/api-client/src/action-recovery"
import {isRetiredMerchantPath} from "@/lib/merchant-surface-retirement"
import {MerchantSessionScope} from "./merchant-session-context"
export function MerchantBoundary({children}:{children:ReactNode}){
 const path=usePathname()
 const retiredRoute=isRetiredMerchantPath(path)
 const protectedRoute=!retiredRoute&&(path==="/account"||path==="/spaces"||path.startsWith("/w/"))
 const [guard]=useState(()=>new SessionBoundary(teamAPI,clearBrowserActionRecovery,alignBrowserActionRecovery))
 const state=useSyncExternalStore(guard.subscribe,guard.snapshot,guard.snapshot)
 useEffect(()=>{
  const validate=()=>{if(protectedRoute)void guard.check(path)}
  validate()
  const suspend=()=>{if(protectedRoute)flushSync(()=>guard.invalidate())}
  const visibility=()=>{if(document.visibilityState==="hidden")suspend();else validate()}
  const restore=(event:PageTransitionEvent)=>{if(event.persisted)validate()}
  const off=onSessionChange("merchant",()=>{if(protectedRoute){flushSync(()=>guard.invalidate(true));validate()}else window.location.reload()})
  window.addEventListener("pagehide",suspend);window.addEventListener("focus",validate);window.addEventListener("pageshow",restore);document.addEventListener("visibilitychange",visibility)
  return()=>{off();guard.dispose();window.removeEventListener("pagehide",suspend);window.removeEventListener("focus",validate);window.removeEventListener("pageshow",restore);document.removeEventListener("visibilitychange",visibility)}
 },[guard,path,protectedRoute])
 useEffect(()=>{if(!protectedRoute||!state.destination)return;if(state.destination==="reload")window.location.reload();else window.location.replace(state.destination)},[protectedRoute,state.destination])
 const sameRoute=state.validatedPath===path
 const mounted=!protectedRoute||(!!state.treeScope&&sameRoute)
 const allowed=!protectedRoute||(state.status==="allowed"&&sameRoute)
 if(retiredRoute)return <main className="mx-auto flex min-h-svh max-w-lg flex-col justify-center gap-5 p-8"><h1 className="text-2xl font-semibold">旧业务入口已下线</h1><p className="text-sm text-muted-foreground">请使用新版用户控制台管理工作空间、Credits 和 AI 运行。</p><a className="text-sm underline" href="/zh-CN/app">打开用户控制台</a></main>
 return <><div key={protectedRoute?state.treeScope:"public"} hidden={!allowed} inert={!allowed}><MerchantSessionScope value={state.treeScope}>{mounted?children:null}</MerchantSessionScope></div>{!allowed&&<main className="mx-auto flex min-h-svh max-w-lg flex-col justify-center gap-5 p-8"><h1 className="text-2xl font-semibold">{state.status==="checking"?"正在核对访问权限…":"当前页面无法继续访问"}</h1><p role={state.status==="blocked"?"alert":"status"} className="text-sm text-muted-foreground">{state.error||"确认当前账号与空间权限后继续；原输入在核对期间保留。"}</p>{state.status==="blocked"&&!state.destination&&<><Button variant="outline" onClick={()=>void guard.check(path)}>重新核对</Button><a href="/spaces" className="text-sm underline">返回空间列表</a><a href="/login" className="text-sm underline">账号登录</a></>}</main>}</>
}
