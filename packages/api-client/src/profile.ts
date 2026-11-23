import {AuthError,siteJSON} from "./auth.ts"
import type {components} from "./schema.d.ts"
export type PersonalProfile=components["schemas"]["PersonalProfile"]
export type ProfileInput=components["schemas"]["PersonalProfileInput"]
export async function getPersonalProfile(signal?:AbortSignal):Promise<PersonalProfile>{return await siteJSON("merchant","/api/v1/auth/profile","GET",undefined,{},signal) as PersonalProfile}
export async function savePersonalProfile(input:ProfileInput,signal?:AbortSignal):Promise<PersonalProfile>{return await siteJSON("merchant","/api/v1/auth/profile","PATCH",input,{},signal) as PersonalProfile}
export async function uploadPersonalAvatar(file:Blob,revision:string,signal?:AbortSignal,transport:typeof fetch=fetch):Promise<PersonalProfile>{
 const csrf=await siteJSON("merchant","/api/v1/auth/csrf","GET",undefined,{},signal,transport) as {csrfToken:string}
 if(!csrf.csrfToken)throw new AuthError("CSRF_REJECTED")
 const response=await transport("/api/v1/auth/profile/avatar",{method:"POST",credentials:"same-origin",cache:"no-store",referrerPolicy:"origin",signal,headers:{"Content-Type":file.type,"X-CSRF-Token":csrf.csrfToken,"X-Profile-Revision":revision},body:file})
 if(!response.ok){const error=await response.json().catch(()=>null);throw new AuthError(typeof error?.code==="string"?error.code:"SERVICE_UNAVAILABLE")}
 return await response.json() as PersonalProfile
}
