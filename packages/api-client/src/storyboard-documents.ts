import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"
export type StoryboardDocument = components["schemas"]["StoryboardDocument"]
export type StoryboardContent = components["schemas"]["StoryboardDocumentContent"]
export type StoryboardShot = components["schemas"]["StoryboardDocumentShot"]
export type StoryboardAudio = components["schemas"]["StoryboardDocumentAudio"]
export type StoryboardCaptionAlignment = components["schemas"]["StoryboardCaptionAlignment"]
export type NarrationSentence = components["schemas"]["NarrationSentence"]
export type NativeVideoPlanCandidate = components["schemas"]["NativeVideoPlanCandidate"]
export type StoryboardCaptionCue = components["schemas"]["StoryboardCaptionCue"]
export type StoryboardProfileReference = components["schemas"]["StoryboardProfileReference"]
export type NarrationAlignmentInput = components["schemas"]["NarrationAlignmentInput"]
export type NarrationAlignmentCandidate = components["schemas"]["NarrationAlignmentCandidate"]
export type StoryboardDocumentWrite = components["schemas"]["StoryboardDocumentWrite"]
export type StoryboardDocumentConfirmation = components["schemas"]["StoryboardDocumentConfirmation"]
const root = (wid: string, pid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}/projects/${encodeURIComponent(pid)}`
export function storyboardUploadedAudioUrl(wid: string, pid: string, revision: string, track: string) {
  return `${root(wid, pid)}/storyboard/document/versions/${encodeURIComponent(revision)}/audio/${encodeURIComponent(track)}/preview`
}
export const storyboardDocuments = {
  previewNarration: (wid:string,pid:string,input:NarrationAlignmentInput,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/document/narration-alignment-candidates`,'POST',input,{},signal) as Promise<NarrationAlignmentCandidate>,
  adoptNarration: (wid:string,pid:string,input:NarrationAlignmentCandidate,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/document/narration-alignment`,'PUT',input,{},signal) as Promise<StoryboardDocument>,
  licenses: (wid:string,pid:string,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/licenses`,'GET',undefined,{},signal) as Promise<components['schemas']['ProjectLicenses']>,
  removeRequirement: (wid:string,pid:string,input:components['schemas']['LicenseRequirement'],signal?:AbortSignal) => {
    const {subjectType,subjectId,purpose,region}=input
    return siteJSON('merchant',`${root(wid,pid)}/license-requirements/remove`,'POST',{subjectType,subjectId,purpose,region},{},signal) as Promise<components['schemas']['ProjectLicenses']>
  },
  get: (wid: string, pid: string, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/storyboard/document`, "GET", undefined, {}, signal) as Promise<StoryboardDocument>,
  save: (wid: string, pid: string, input: StoryboardDocumentWrite, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/storyboard/document`, "PUT", input, {}, signal) as Promise<StoryboardDocument>,
  confirm: (wid: string, pid: string, input: StoryboardDocumentConfirmation, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/storyboard/document/confirm`, "POST", input, {}, signal) as Promise<StoryboardDocument>,
  version: (wid: string, pid: string, revision: string, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/storyboard/document/versions/${encodeURIComponent(revision)}`, "GET", undefined, {}, signal) as Promise<StoryboardDocument>,
  checkLicenses: (wid: string, pid: string, revision: string, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/license-checks`, "POST", {expectedProjectRevision:revision}, {}, signal) as Promise<components["schemas"]["ProjectLicenseCheck"]>,
  confirmLicenses: (wid: string, pid: string, checkId: string, revision: string, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/license-checks/${encodeURIComponent(checkId)}/confirm`, "POST", {expectedProjectRevision:revision}, {}, signal) as Promise<components["schemas"]["ProjectLicenseCheck"]>,
}
export type MarketingBudget = components["schemas"]["MarketingBudget"]
export type StoryboardBudgetQuote = components["schemas"]["StoryboardBudgetQuote"]
export type StoryboardProductionInput = components["schemas"]["StoryboardProductionInput"]
export type StoryboardProductionReceipt = components["schemas"]["StoryboardProductionReceipt"]
export type StoryboardProductionStatus = components["schemas"]["StoryboardProductionStatus"]
export const storyboardProduction = {
  status: (wid: string, pid: string, taskId: string, revision: string, signal?: AbortSignal) => siteJSON("merchant", `${root(wid,pid)}/storyboard/production/${encodeURIComponent(taskId)}/${encodeURIComponent(revision)}`, "GET", undefined, {}, signal) as Promise<StoryboardProductionStatus>,
  previewNativePlan: (wid:string,pid:string,input:components["schemas"]["NativeVideoPlanInput"],signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/native-video-plan`,'POST',input,{},signal) as Promise<components["schemas"]["NativeVideoPlanCandidate"]>,
  budgets: (wid:string,pid:string,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/budgets`,'GET',undefined,{},signal) as Promise<{items:MarketingBudget[]}>,
  quote: (wid:string,pid:string,input:StoryboardProductionInput,key:string,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/budget-quotes`,'POST',input,{'Idempotency-Key':key},signal) as Promise<StoryboardBudgetQuote>,
  release: (wid:string,pid:string,input:StoryboardProductionInput,key:string,signal?:AbortSignal) => siteJSON('merchant',`${root(wid,pid)}/storyboard/production`,'POST',input,{'Idempotency-Key':key},signal) as Promise<StoryboardProductionReceipt>,
}
