import {AuthError,type AuthSession} from "./auth.ts"
import type { Workspace } from "./workspaces.ts"
export interface BoundaryAPI {session(signal:AbortSignal):Promise<AuthSession>;workspace(id:string,signal:AbortSignal):Promise<Workspace>}
export interface BoundaryState {status:"checking"|"allowed"|"blocked";userId:string;scope:string;treeScope:string;validatedPath:string;error:string;errorCode:string;destination:string|null}
export function cacheScope(domain:string,userId:string,workspaceId?:string){return JSON.stringify([domain,userId,workspaceId??null])}
function localeForPath(path:string){const match=/^\/([^/]+)\/app(?:\/|$)/.exec(path);if(!match)return null;return match[1]==="en-US"?"en-US":"zh-CN"}
function workspaceFromPath(path:string){const locale=/^\/[^/]+\/app\/workspaces\/([^/]+)(?:\/|$)/.exec(path);return locale?decodeURIComponent(locale[1]):undefined}
function loginDestination(path:string, returnTo: string){const locale=localeForPath(path);return locale?`/${locale}/login?returnTo=${encodeURIComponent(returnTo)}`:`/zh-CN/login?returnTo=${encodeURIComponent(returnTo)}`}
function homeDestination(path:string){const locale=localeForPath(path);return locale?`/${locale}/app`:"/zh-CN/app"}
export class SessionBoundary {
 private state:BoundaryState={status:"checking",userId:"",scope:"",treeScope:"",validatedPath:"",error:"",errorCode:"",destination:null}
 private listeners=new Set<()=>void>()
 private api:BoundaryAPI
 private generation=0
 private request?:AbortController
 private user=""
 private workspaceRole=""
 private workspaceId=""
 private accessLost:()=>void
 private scopeChecked:(scope:string)=>void
 constructor(api:BoundaryAPI,accessLost:()=>void=()=>{},scopeChecked:(scope:string)=>void=()=>{}){this.api=api;this.accessLost=accessLost;this.scopeChecked=scopeChecked}
 snapshot=()=>this.state
 subscribe=(fn:()=>void)=>{this.listeners.add(fn);return()=>{this.listeners.delete(fn)}}
 private update(patch:Partial<BoundaryState>){this.state={...this.state,...patch};this.listeners.forEach(fn=>fn())}
 invalidate(discard=false){this.generation++;this.request?.abort();if(discard)this.accessLost();this.update({status:"checking",scope:"",error:"",errorCode:"",destination:null,...(discard?{treeScope:"",userId:"",validatedPath:""}:{})})}
 async check(path:string, returnTo = path){
  this.invalidate();const generation=this.generation;this.request=new AbortController();const signal=this.request.signal
  try{
   const session=await this.api.session(signal);if(generation!==this.generation)return
   if(session.identityDomain!=="user")throw new AuthError("UNAUTHENTICATED")
   if(this.user&&this.user!==session.userId){this.accessLost();this.update({status:"blocked",treeScope:"",userId:"",destination:homeDestination(path),error:"",errorCode:"SESSION_CHANGED"});return}
   const wid=workspaceFromPath(path)
   let role=""
   if(wid){const workspace=await this.api.workspace(wid,signal);if(generation!==this.generation)return;role=workspace.role
    const current=await this.api.session(signal);if(generation!==this.generation)return
    if(current.userId!==session.userId||current.identityDomain!=="user"){this.accessLost();this.update({status:"blocked",treeScope:"",userId:"",destination:homeDestination(path),error:"",errorCode:"SESSION_CHANGED"});return}
    if(this.workspaceId===wid&&this.workspaceRole&&this.workspaceRole!==role){this.accessLost();this.update({status:"blocked",treeScope:"",scope:"",destination:"reload",error:"",errorCode:"ROLE_CHANGED"});return}
   }
   this.user=session.userId;this.workspaceId=wid??"";this.workspaceRole=role
   this.scopeChecked(cacheScope("user",session.userId,wid))
   this.update({status:"allowed",userId:session.userId,scope:cacheScope("user",session.userId,wid),treeScope:cacheScope("user",session.userId,wid),validatedPath:path,error:"",errorCode:"",destination:null})
  }catch(error){if(generation!==this.generation)return;if(error instanceof AuthError&&["UNAUTHENTICATED","FORBIDDEN","NOT_FOUND","WORKSPACE_RESTRICTED","EMAIL_VERIFICATION_REQUIRED"].includes(error.code))this.accessLost();this.update({status:"blocked",treeScope:"",scope:"",userId:"",destination:error instanceof AuthError&&error.code==="UNAUTHENTICATED"?loginDestination(path, returnTo):null,error:"",errorCode:error instanceof AuthError?error.code:"UNKNOWN"})}
 }
 dispose(){this.generation++;this.request?.abort()}
}
