import { AuthError } from "./auth.ts"
import type { UiMessage } from "./ui-message.ts"
import type { TeamAPI, TeamMember, TeamRole, TeamInvitation } from "./team.ts"
import type { Workspace } from "./workspaces.ts"
export interface TeamState {
 workspace:Workspace|null;userId:string;members:TeamMember[];invitations:TeamInvitation[]
 memberCursor:string|null;inviteCursor:string|null;search:string;pending:boolean;error:UiMessage|null;notice:UiMessage|null;needsReauth:boolean;authRequired:boolean
}
const manages=(w:Workspace|null)=>!!w&&(w.role==="owner"||w.role==="admin")
const uniqueMembers=(items:TeamMember[])=>Array.from(new Map(items.map(x=>[x.userId,x])).values())
const uniqueInvitations=(items:TeamInvitation[])=>Array.from(new Map(items.map(x=>[x.id,x])).values())
const errorKeys:Record<string,string>={CONFLICT:"errors.conflict",FORBIDDEN:"errors.forbidden",INVALID_INPUT:"errors.invalidInput",NOT_FOUND:"errors.notFound",REAUTHENTICATION_REQUIRED:"errors.reauthenticationRequired",UNAUTHENTICATED:"errors.unauthenticated",LAST_OWNER_REQUIRED:"errors.lastOwnerRequired"}
const errorMessage=(error:unknown):UiMessage=>error instanceof AuthError?{key:errorKeys[error.code]??"errors.generic"}:{key:"errors.connection"}
export class TeamStore {
 private api:TeamAPI
 private scope=""
 private generation=0
 private request?:AbortController
 private listeners=new Set<()=>void>()
 private intent:{scope:string,email:string,role:TeamRole,key:string}|null=null
 private state:TeamState={workspace:null,userId:"",members:[],invitations:[],memberCursor:null,inviteCursor:null,search:"",pending:false,error:null,notice:null,needsReauth:false,authRequired:false}
 constructor(api:TeamAPI){this.api=api}
 snapshot=()=>this.state
 subscribe=(listener:()=>void)=>{this.listeners.add(listener);return()=>{this.listeners.delete(listener)}}
 private update(patch:Partial<TeamState>){this.state={...this.state,...patch};this.listeners.forEach(fn=>fn())}
 private begin(){this.request?.abort();this.request=new AbortController();const generation=++this.generation;this.update({pending:true,error:null,notice:null});return {generation,signal:this.request.signal}}
 private finish(generation:number){if(generation===this.generation)this.update({pending:false})}
 private fail(generation:number,error:unknown){
  if(generation!==this.generation)return
  const code=error instanceof AuthError?error.code:""
  if(code==="UNAUTHENTICATED"||code==="FORBIDDEN"||code==="NOT_FOUND")this.update({workspace:null,members:[],invitations:[],memberCursor:null,inviteCursor:null,authRequired:code==="UNAUTHENTICATED"})
  this.update({error:error instanceof AuthError&&code==="UNAUTHENTICATED"?{key:"errors.authRequired"}:errorMessage(error),needsReauth:code==="REAUTHENTICATION_REQUIRED"||this.state.needsReauth})
 }
 private async read(id:string,search:string,generation:number,signal:AbortSignal){
  const workspace=await this.api.workspace(id,signal)
  if(generation!==this.generation)return
  this.update({workspace,...(!manages(workspace)?{invitations:[],inviteCursor:null}:{})})
  const [session,members,invitations]=await Promise.all([this.api.session(signal),this.api.members(id,search,null,signal),manages(workspace)?this.api.invitations(id,null,signal):Promise.resolve({items:[] as TeamInvitation[],pageInfo:{nextCursor:null}})])
  if(generation!==this.generation)return
  if(this.state.userId&&this.state.userId!==session.userId)this.intent=null
  this.update({workspace,userId:session.userId,members:members.items,invitations:invitations.items,memberCursor:members.pageInfo.nextCursor,inviteCursor:invitations.pageInfo.nextCursor,search,authRequired:false})
 }
 async load(id:string,search?:string){
  search ??= id===this.scope?this.state.search:""
  if(id!==this.scope){this.scope=id;this.intent=null;this.update({workspace:null,userId:"",members:[],invitations:[],memberCursor:null,inviteCursor:null,needsReauth:false,search:""})}
  search=search.trim()
  const {generation,signal}=this.begin()
  try{await this.read(id,search,generation,signal)}catch(error){this.fail(generation,error)}finally{this.finish(generation)}
 }
 private async mutate(action:(id:string,signal:AbortSignal)=>Promise<unknown>,notice:UiMessage){
  if(this.state.pending||!this.state.workspace)return false
  const id=this.state.workspace.id,{generation,signal}=this.begin()
  try{
   await action(id,signal)
   if(generation!==this.generation)return false
   try{await this.read(id,this.state.search,generation,signal)}catch(error){this.fail(generation,error);if(generation===this.generation)this.update({notice:{key:"notices.submittedRefreshFailed"}});return generation===this.generation}
   if(generation!==this.generation)return false
   this.update({notice});return true
  }catch(error){this.fail(generation,error);return false}finally{this.finish(generation)}
 }
 async invite(email:string,role:TeamRole){
  if(this.state.pending||!this.state.workspace)return false
  email=email.trim().toLowerCase();const scope=this.state.workspace.id+":"+this.state.userId
  if(!this.intent||this.intent.scope!==scope||this.intent.email!==email||this.intent.role!==role)this.intent={scope,email,role,key:crypto.randomUUID()}
  const intent=this.intent
  const success=await this.mutate((id,signal)=>this.api.invite(id,email,role,intent.key,signal),{key:"notices.invited"})
  if(success&&this.intent===intent)this.intent=null
  return success
 }
 async changeRole(member:TeamMember,role:TeamRole){return this.mutate((id,signal)=>this.api.role(id,member,role,signal),{key:"notices.roleChanged"})}
 async remove(member:TeamMember){return this.mutate((id,signal)=>this.api.remove(id,member,signal),{key:"notices.memberRemoved"})}
 async revoke(id:string){return this.mutate((wid,signal)=>this.api.revoke(wid,id,signal),{key:"notices.invitationRevoked"})}
 async verify(password:string){
  if(this.state.pending)return false
  const {generation,signal}=this.begin()
  try{await this.api.verify(password,signal);if(generation!==this.generation)return false;this.update({needsReauth:false,notice:{key:"notices.reauthenticated"}});return true}catch(error){this.fail(generation,error);return false}finally{this.finish(generation)}
 }
 async moreMembers(){
  if(this.state.pending||!this.state.workspace||!this.state.memberCursor)return
  const id=this.state.workspace.id,cursor=this.state.memberCursor,search=this.state.search,{generation,signal}=this.begin()
  try{const [workspace,session,page]=await Promise.all([this.api.workspace(id,signal),this.api.session(signal),this.api.members(id,search,cursor,signal)]);if(generation!==this.generation)return
   if(session.userId!==this.state.userId){this.update({workspace:null,members:[],invitations:[],memberCursor:null,inviteCursor:null,error:{key:"errors.sessionChanged"}});return}
   this.update({workspace,members:uniqueMembers([...this.state.members,...page.items]),memberCursor:page.pageInfo.nextCursor,...(!manages(workspace)?{invitations:[],inviteCursor:null}:{})})
  }catch(error){this.fail(generation,error)}finally{this.finish(generation)}
 }
 async moreInvitations(){
  if(this.state.pending||!this.state.workspace||!this.state.inviteCursor)return
  const id=this.state.workspace.id,cursor=this.state.inviteCursor,{generation,signal}=this.begin()
  try{const page=await this.api.invitations(id,cursor,signal);if(generation===this.generation)this.update({invitations:uniqueInvitations([...this.state.invitations,...page.items]),inviteCursor:page.pageInfo.nextCursor})}catch(error){this.fail(generation,error)}finally{this.finish(generation)}
 }
 dispose(){this.generation++;this.request?.abort()}
}
