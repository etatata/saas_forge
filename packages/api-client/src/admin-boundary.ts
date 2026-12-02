import { safeAdminReturnTo } from "./admin-return-path.ts"
import {AuthError,type AuthSession} from "./auth.ts"
import {defaultLocale} from "./locale.ts"
export interface AdminBoundaryAPI {session(signal:AbortSignal):Promise<AuthSession>}
export interface AdminBoundaryState {status:"checking"|"allowed"|"blocked";userId:string;email:string;permissions:string[];error:string;destination:string|null}
export type AdminBoundaryOptions = { locale?: string; pathname?: string }
function loginPath(options: AdminBoundaryOptions) {
 const locale = options.locale === "zh-CN" || options.locale === "en-US" ? options.locale : ""
 const path = locale ? `/${locale}/admin/login` : `/${defaultLocale}/admin/login`
 const returnTo = safeAdminReturnTo(options.pathname) ? options.pathname : ""
 return returnTo ? `${path}?returnTo=${encodeURIComponent(returnTo)}` : path
}
export class AdminSessionBoundary {
 private state:AdminBoundaryState={status:"checking",userId:"",email:"",permissions:[],error:"",destination:null}
 private listeners=new Set<()=>void>()
 private api:AdminBoundaryAPI
 private generation=0
 private request?:AbortController
 private user=""
 private permissions=""
 private options: AdminBoundaryOptions
 constructor(api:AdminBoundaryAPI, options: AdminBoundaryOptions = {}){this.api=api;this.options=options}
 snapshot=()=>this.state
 subscribe=(fn:()=>void)=>{this.listeners.add(fn);return()=>{this.listeners.delete(fn)}}
 private update(patch:Partial<AdminBoundaryState>){this.state={...this.state,...patch};this.listeners.forEach(fn=>fn())}
 invalidate(discard=false){this.generation++;this.request?.abort();this.update({status:"checking",error:"",destination:null,...(discard?{userId:"",email:"",permissions:[]}:{})})}
 async check(){
  this.invalidate();const generation=this.generation;this.request=new AbortController()
  try{
   const session=await this.api.session(this.request.signal);if(generation!==this.generation)return
   if(session.identityDomain!=="admin")throw new AuthError("UNAUTHENTICATED")
   if(this.user&&this.user!==session.userId){this.update({status:"blocked",userId:"",email:"",permissions:[],destination:"reload",error:"SESSION_CHANGED"});return}
   const permissions=JSON.stringify([...session.permissions].sort())
   if(this.user&&this.permissions!==permissions){this.update({status:"blocked",userId:"",email:"",permissions:[],destination:"reload",error:"SESSION_CHANGED"});return}
   this.user=session.userId;this.permissions=permissions
   this.update({status:"allowed",userId:session.userId,email:session.email,permissions:[...session.permissions],error:"",destination:null})
  }catch(error){if(generation!==this.generation)return;this.update({status:"blocked",userId:"",email:"",permissions:[],destination:error instanceof AuthError&&error.code==="UNAUTHENTICATED"?loginPath(this.options):null,error:error instanceof AuthError?error.code:"SERVICE_UNAVAILABLE"})}
 }
 dispose(){this.generation++;this.request?.abort()}
}
