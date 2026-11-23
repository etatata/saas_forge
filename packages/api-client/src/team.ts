import type { components } from "./schema.d.ts"
import { siteJSON, type AuthSession } from "./auth.ts"
import { workspaceAPI, type Workspace } from "./workspaces.ts"
export type TeamMember = components["schemas"]["TeamMember"]
export type TeamInvitation = components["schemas"]["TeamInvitation"]
export type TeamRole = components["schemas"]["WorkspaceRole"]
export type TeamMembersPage = components["schemas"]["TeamMembersPage"]
export type TeamInvitationsPage = components["schemas"]["TeamInvitationsPage"]
export type InvitationReceipt = components["schemas"]["InvitationReceipt"]
export type InvitationPreview = components["schemas"]["TeamInvitationPreview"]
export type MemberFeeLimit = components["schemas"]["MemberFeeLimit"]
export type MemberFeeLimitInput = components["schemas"]["MemberFeeLimitInput"]
export interface TeamAPI {
  workspace(id:string,signal:AbortSignal):Promise<Workspace>
  session(signal:AbortSignal):Promise<AuthSession>
  members(id:string,search:string,cursor:string|null,signal:AbortSignal):Promise<TeamMembersPage>
  invitations(id:string,cursor:string|null,signal:AbortSignal):Promise<TeamInvitationsPage>
  invite(id:string,email:string,role:TeamRole,key:string,signal:AbortSignal):Promise<InvitationReceipt>
  revoke(id:string,invitation:string,signal:AbortSignal):Promise<void>
  role(id:string,member:TeamMember,role:TeamRole,signal:AbortSignal):Promise<TeamMember>
  remove(id:string,member:TeamMember,signal:AbortSignal):Promise<void>
  verify(password:string,signal:AbortSignal):Promise<void>
}
const base=(id:string)=>`/api/v1/workspaces/${encodeURIComponent(id)}`
const feeLimits = (workspace: string, member: string) => `${base(workspace)}/members/${encodeURIComponent(member)}/fee-limits`
export async function readMemberFeeLimit(workspace: string, member: string, signal?: AbortSignal) {
  return await siteJSON("merchant", feeLimits(workspace, member), "GET", undefined, {}, signal) as MemberFeeLimit
}
export async function updateMemberFeeLimit(workspace: string, member: string, input: MemberFeeLimitInput, action: string, signal?: AbortSignal) {
  return await siteJSON("merchant", feeLimits(workspace, member), "PUT", input, { "Idempotency-Key": action }, signal) as MemberFeeLimit
}
export const teamAPI:TeamAPI={
 workspace:workspaceAPI.get,
 async session(signal){return await siteJSON("merchant","/api/v1/auth/session","GET",undefined,{},signal) as AuthSession},
 async members(id,search,cursor,signal){const q=new URLSearchParams({limit:"20"});if(search)q.set("q",search);if(cursor)q.set("cursor",cursor);return await siteJSON("merchant",`${base(id)}/members?${q}`,"GET",undefined,{},signal) as TeamMembersPage},
 async invitations(id,cursor,signal){const q=new URLSearchParams({limit:"20"});if(cursor)q.set("cursor",cursor);return await siteJSON("merchant",`${base(id)}/invitations?${q}`,"GET",undefined,{},signal) as TeamInvitationsPage},
 async invite(id,email,role,key,signal){return await siteJSON("merchant",`${base(id)}/invitations`,"POST",{email,role} satisfies components["schemas"]["TeamInviteInput"],{"Idempotency-Key":key},signal) as InvitationReceipt},
 async revoke(id,invitation,signal){await siteJSON("merchant",`${base(id)}/invitations/${encodeURIComponent(invitation)}`,"DELETE",undefined,{},signal)},
 async role(id,member,role,signal){return await siteJSON("merchant",`${base(id)}/members/${encodeURIComponent(member.userId)}`,"PATCH",{role,expectedRevision:member.revision} satisfies components["schemas"]["TeamRoleInput"],{},signal) as TeamMember},
 async remove(id,member,signal){await siteJSON("merchant",`${base(id)}/members/${encodeURIComponent(member.userId)}`,"DELETE",{expectedRevision:member.revision} satisfies components["schemas"]["TeamRevisionInput"],{},signal)},
 async verify(password,signal){await siteJSON("merchant","/api/v1/auth/reauth","POST",{password} satisfies components["schemas"]["ReauthInput"],{},signal)},
}
export async function previewInvitation(token:string,signal?:AbortSignal):Promise<InvitationPreview>{return await siteJSON("merchant","/api/v1/auth/invitations/preview","POST",{token} satisfies components["schemas"]["InvitationTokenInput"],{},signal) as InvitationPreview}
export async function acceptInvitation(token:string,key:string):Promise<components["schemas"]["WorkspaceEntry"]>{return await siteJSON("merchant","/api/v1/auth/invitations/accept","POST",{token} satisfies components["schemas"]["InvitationTokenInput"],{"Idempotency-Key":key}) as components["schemas"]["WorkspaceEntry"]}
