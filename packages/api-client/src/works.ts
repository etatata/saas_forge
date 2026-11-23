import { AuthError, siteJSON } from "./auth.ts"
import type { components, operations } from "./schema.d.ts"

export type WorkReviewVersion = components["schemas"]["WorkReviewVersion"]
export type WorkReviewList = components["schemas"]["WorkReviewList"]
export type WorkInspectionView = components["schemas"]["WorkInspectionView"]
export type SampleContinuationInput = components["schemas"]["SampleContinuationInput"]
export type SampleContinuationReceipt = components["schemas"]["SampleContinuationReceipt"]
export type WorkFilePurpose = operations["readWorkFile"]["parameters"]["query"]["purpose"]
export type WorkAcceptanceInput = components["schemas"]["WorkAcceptanceInput"]
export type WorkAcceptanceReceipt = components["schemas"]["WorkAcceptanceReceipt"]
export type WorkAppealInput = components["schemas"]["WorkAppealInput"]
export type WorkAppealReceipt = components["schemas"]["WorkAppealReceipt"]
export type WorkAppealReason = components["schemas"]["WorkAppealReason"]
export type WorkFactsConflict = components["schemas"]["WorkFactsConflict"]
export type WorkPackageInput = components["schemas"]["WorkPackageInput"]
export type WorkPackageResponse = components["schemas"]["WorkPackageResponse"]
export type WorkPackageFactsConflict = components["schemas"]["WorkPackageFactsConflict"]

export function workPackageItem(work: Pick<WorkReviewVersion, "taskId" | "workVersionId" | "file">): WorkPackageInput["items"][number] | null {
  if (!work.file) return null
  return {
    taskId: work.taskId,
    workVersionId: work.workVersionId,
    fileId: work.file.fileId,
    fileVersionId: work.file.fileVersionId,
    sha256: work.file.sha256,
  }
}
export type WorkMaterial = operations["saveWorkMaterial"]["responses"][200]["content"]["application/json"]
export type WorkMaterialPage = operations["listWorkMaterials"]["responses"][200]["content"]["application/json"]

export class WorkFactsConfirmationError extends Error {
  readonly conflict: WorkFactsConflict

  constructor(conflict: WorkFactsConflict) {
    super("WORK_FACTS_CONFIRMATION_REQUIRED")
    this.conflict = conflict
  }
}

export class WorkPackageFactsConfirmationError extends Error {
  readonly conflict: WorkPackageFactsConflict

  constructor(conflict: WorkPackageFactsConflict) {
    super("WORK_FACTS_CONFIRMATION_REQUIRED")
    this.conflict = conflict
  }
}

function checkWorkFactsConflict(status: number, error: Partial<WorkFactsConflict> | null) {
  if (status === 409 && error?.code === "WORK_FACTS_CONFIRMATION_REQUIRED" &&
    typeof error.confirmation === "string" && Array.isArray(error.changes)) {
    throw new WorkFactsConfirmationError({ code: error.code, confirmation: error.confirmation, changes: error.changes })
  }
}

function checkWorkPackageFactsConflict(status: number, error: Partial<WorkPackageFactsConflict> | null) {
  if (status === 409 && error?.code === "WORK_FACTS_CONFIRMATION_REQUIRED" && Array.isArray(error.confirmations)) {
    throw new WorkPackageFactsConfirmationError(error as WorkPackageFactsConflict)
  }
}

function workPath(workspaceId: string, projectId: string, versionId: string) {
  const [workspace, project, version] = [workspaceId, projectId, versionId].map(encodeURIComponent)
  return `/api/v1/workspaces/${workspace}/projects/${project}/works/${version}`
}

export async function readWorkReview(workspaceId: string, projectId: string, versionId: string, signal?: AbortSignal) {
  return await siteJSON("merchant", workPath(workspaceId, projectId, versionId), "GET", undefined, {}, signal) as WorkReviewVersion
}

export async function readWorkInspections(workspaceId: string, projectId: string, versionId: string, signal?: AbortSignal) {
  return await siteJSON("merchant", `${workPath(workspaceId, projectId, versionId)}/inspections`,
    "GET", undefined, {}, signal) as WorkInspectionView
}

export async function continueSampleProduction(workspaceId: string, projectId: string, versionId: string, input: SampleContinuationInput, key: string, signal: AbortSignal) {
  return await siteJSON("merchant", `${workPath(workspaceId, projectId, versionId)}/sample-continuation`,
    "POST", input, { "Idempotency-Key": key }, signal) as SampleContinuationReceipt
}

export async function listWorkReviews(workspaceId: string, after: string, signal?: AbortSignal) {
  const query = after ? `?${new URLSearchParams({ after })}` : ""
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/works${query}`,
    "GET", undefined, {}, signal) as WorkReviewList
}

export async function readWorkPackage(workspaceId: string, projectId: string, input: WorkPackageInput, signal?: AbortSignal) {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}/work-package`,
    "POST", input, {}, signal, async (...args) => {
      const response = await fetch(...args)
      if (response.status === 409) checkWorkPackageFactsConflict(response.status, await response.clone().json().catch(() => null))
      return response
    }) as WorkPackageResponse
}

export async function acceptWorkVersion(workspaceId: string, work: WorkReviewVersion, input: WorkAcceptanceInput, key: string, signal: AbortSignal) {
  return await siteJSON("merchant", `${workPath(workspaceId, work.projectId, work.workVersionId)}/acceptance`,
    "POST", input, { "Idempotency-Key": key }, signal) as WorkAcceptanceReceipt
}

export async function submitWorkAppeal(workspaceId: string, work: WorkReviewVersion, input: WorkAppealInput, key: string, signal: AbortSignal) {
  return await siteJSON("merchant", `${workPath(workspaceId, work.projectId, work.workVersionId)}/quality-appeals`,
    "POST", input, { "Idempotency-Key": key }, signal) as WorkAppealReceipt
}

type ExactWorkFile = Pick<WorkReviewVersion, "projectId" | "workVersionId" | "taskId" | "file">

export function workFileURL(workspaceId: string, work: ExactWorkFile, purpose: WorkFilePurpose) {
  if (!work.file) throw new AuthError("NOT_FOUND")
  const { fileId, fileVersionId, sha256 } = work.file
  const query = new URLSearchParams({ taskId: work.taskId, fileId, fileVersionId, sha256, purpose })
  return `${workPath(workspaceId, work.projectId, work.workVersionId)}/file?${query}`
}

export function workInspectionPlaybackURL(workspaceId: string, projectId: string, view: WorkInspectionView) {
  if (!view.playbackRequestable) throw new AuthError("FORBIDDEN")
  const window = view.window
  if (!window || !Number.isSafeInteger(window.startMs) || !Number.isSafeInteger(window.endMs) ||
      window.startMs < 0 || window.endMs <= window.startMs || window.endMs > (view.durationMs ?? 0)) {
    throw new AuthError("INVALID_INPUT")
  }
  const url = workFileURL(workspaceId, { ...view, projectId }, "review_playback")
  if (window.full) return url
  return `${url}#t=${window.startMs / 1000},${window.endMs / 1000}`
}

export async function readWorkAttachment(workspaceId: string, work: WorkReviewVersion, purpose: Exclude<WorkFilePurpose, "review_playback">, signal: AbortSignal, confirmation?: string) {
  const response = await fetch(workFileURL(workspaceId, work, purpose), {
    credentials: "same-origin",
    cache: "no-store",
    referrerPolicy: "origin",
    headers: confirmation ? { "Work-Facts-Confirmation": confirmation } : undefined,
    signal,
  })
  if (!response.ok) {
    const error = await response.json().catch(() => null)
    checkWorkFactsConflict(response.status, error)
    throw new AuthError(typeof error?.code === "string" ? error.code : "SERVICE_UNAVAILABLE")
  }
  if (response.headers.get("Content-Type") !== "video/mp4") throw new AuthError("SERVICE_UNAVAILABLE")
  return response.blob()
}

export async function saveWorkMaterial(workspaceId: string, work: ExactWorkFile, signal: AbortSignal, confirmation?: string) {
  if (!work.file) throw new AuthError("NOT_FOUND")
  const input = { taskId: work.taskId, ...work.file, confirmation }
  return await siteJSON("merchant", `${workPath(workspaceId, work.projectId, work.workVersionId)}/material`,
    "POST", input, {}, signal, async (...args) => {
      const response = await fetch(...args)
      if (response.status === 409) checkWorkFactsConflict(response.status, await response.clone().json().catch(() => null))
      return response
    }) as WorkMaterial
}

export async function listWorkMaterials(workspaceId: string, after: string | null, signal: AbortSignal) {
  const query = after ? `?${new URLSearchParams({ after })}` : ""
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/work-materials${query}`,
    "GET", undefined, {}, signal) as WorkMaterialPage
}

export type WorkVersionHistory = components["schemas"]["WorkVersionHistory"]

export async function listWorkVersionHistory(workspaceId: string, workId: string, after: string, signal: AbortSignal) {
  const query = after ? `?${new URLSearchParams({ after })}` : ""
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/works/${encodeURIComponent(workId)}/versions${query}`,
    "GET", undefined, {}, signal) as WorkVersionHistory
}
