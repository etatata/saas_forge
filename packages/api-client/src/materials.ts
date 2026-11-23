import { AuthError, siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type MaterialUpload = components["schemas"]["DevelopmentUpload"]
export type MaterialPage = { items: MaterialUpload[]; nextCursor: string | null }
export type MaterialFolder = components["schemas"]["MaterialFolder"]

export class MaterialUploadError extends Error {
  upload: MaterialUpload
  constructor(upload: MaterialUpload) {
    super(upload.failureCode === "MEDIA_INVALID" ? "媒体解析失败，请检查文件后重新上传。" : "素材尚未通过验证，请重试。")
    this.upload = upload
  }
}
function validated(upload: MaterialUpload) {
  if (upload.state !== "ready") throw new MaterialUploadError(upload)
  return upload
}

export async function retryMaterialValidation(workspaceId: string, upload: MaterialUpload, signal?: AbortSignal): Promise<MaterialUpload> {
  const base = `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(upload.id)}`
  if (upload.state === "rejected") await siteJSON("merchant", `${base}/retry`, "POST", undefined, {}, signal)
  return validated(await siteJSON("merchant", `${base}/complete`, "POST", undefined, {}, signal) as MaterialUpload)
}

export async function listMaterialAssets(workspaceId: string, query: Record<string, string> = {}, signal?: AbortSignal): Promise<MaterialPage> {
  const params = new URLSearchParams(Object.entries(query).filter(([, value]) => value))
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/assets${params.size ? `?${params}` : ""}`, "GET", undefined, {}, signal) as MaterialPage
}
export async function listMaterialFolders(workspaceId: string, signal?: AbortSignal): Promise<MaterialFolder[]> {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/asset-folders`, "GET", undefined, {}, signal) as MaterialFolder[]
}
export async function createMaterialFolder(workspaceId: string, name: string, key: string, signal?: AbortSignal): Promise<MaterialFolder> {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/asset-folders`, "POST", { name }, { "Idempotency-Key": key }, signal) as MaterialFolder
}
export async function organizeMaterialAsset(workspaceId: string, uploadId: string, expectedRevision: string, folderId: string | null, tags: string[], signal?: AbortSignal): Promise<MaterialUpload> {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(uploadId)}/organization`, "PATCH", { expectedRevision, folderId, tags }, {}, signal) as MaterialUpload
}
export async function selectMaterialPurpose(workspaceId: string, uploadId: string, purpose = "marketing", signal?: AbortSignal): Promise<MaterialUpload> {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(uploadId)}/purpose`, "POST", { purpose }, {}, signal) as MaterialUpload
}
export function materialPreviewUrl(workspaceId: string, upload: Pick<MaterialUpload, "id" | "versionId">): string {
  return `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(upload.id)}/preview?versionId=${encodeURIComponent(upload.versionId)}`
}
export async function readMaterialPreview(workspaceId: string, upload: Pick<MaterialUpload, "id" | "versionId">, signal: AbortSignal): Promise<Blob> {
  const response = await fetch(materialPreviewUrl(workspaceId, upload), { credentials: "same-origin", cache: "no-store", referrerPolicy: "origin", signal })
  if (!response.ok) {
    const error = await response.json().catch(() => null)
    throw new AuthError(typeof error?.code === "string" ? error.code : "SERVICE_UNAVAILABLE")
  }
  return response.blob()
}
async function digest(file: File): Promise<string> {
  const hash = await crypto.subtle.digest("SHA-256", await file.arrayBuffer())
  return Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, "0")).join("")
}
export async function uploadMaterialFile(workspaceId: string, file: File, key: string, signal?: AbortSignal): Promise<MaterialUpload> {
  const sha256 = await digest(file)
  const created = await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads`, "POST", { name: file.name, contentType: file.type, byteSize: file.size, sha256, rightsBasis: "self_owned" }, { "Idempotency-Key": key }, signal) as MaterialUpload
  if (created.state === "ready") return created
  if (created.state !== "awaiting_upload") return retryMaterialValidation(workspaceId, created, signal)
  const csrf = await siteJSON("merchant", "/api/v1/auth/csrf", "GET", undefined, {}, signal) as { csrfToken: string }
  const put = await fetch(`/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(created.id)}/content`, { method: "PUT", body: file, credentials: "same-origin", cache: "no-store", signal, headers: { "X-CSRF-Token": csrf.csrfToken } })
  if (!put.ok) {
    const error = await put.json().catch(() => null)
    throw new AuthError(typeof error?.code === "string" ? error.code : "SERVICE_UNAVAILABLE")
  }
  return validated(await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/uploads/${encodeURIComponent(created.id)}/complete`, "POST", undefined, {}, signal) as MaterialUpload)
}
