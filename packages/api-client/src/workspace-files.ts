import { siteJSON } from "./auth.ts";
import type { components } from "./schema.d.ts";

export type WorkspaceFile = components["schemas"]["WorkspaceFile"];
export type FileGrant = components["schemas"]["WorkspaceFileGrant"];
export type FileUpload = components["schemas"]["WorkspaceFileUpload"];
type FilePart = components["schemas"]["WorkspaceFilePart"];
type FileInput = components["schemas"]["WorkspaceFileInput"];

export function createWorkspaceFilesAPI(workspaceId: string, transport: typeof fetch = fetch) {
  const base = `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/files`;
  const upload = (id: string) => `/uploads/${encodeURIComponent(id)}`;
  function call<T>(
    path: string,
    method: "GET" | "POST" | "DELETE",
    body?: unknown,
    signal?: AbortSignal,
    headers: Record<string, string> = {},
  ) {
    return siteJSON("user", base + path, method, body, headers, signal, transport) as Promise<T>;
  }
  return {
    list: (signal?: AbortSignal) => call<{ items: WorkspaceFile[] }>("", "GET", undefined, signal),
    create: (input: FileInput, key: string, signal?: AbortSignal) =>
      call<FileUpload>("/uploads", "POST", input, signal, { "Idempotency-Key": key }),
    status: (id: string, signal?: AbortSignal) => call<FileUpload>(upload(id), "GET", undefined, signal),
    part: (id: string, number: number, signal?: AbortSignal) =>
      call<FileGrant>(upload(id) + "/parts/" + number, "POST", undefined, signal),
    complete: (id: string, parts: FilePart[], signal?: AbortSignal) =>
      call<FileUpload>(upload(id) + "/complete", "POST", { parts }, signal),
    cancel: (id: string) => call<void>(upload(id), "DELETE"),
    access: (id: string, intent: "preview" | "download", signal?: AbortSignal) =>
      call<FileGrant>("/" + encodeURIComponent(id) + "/access?intent=" + intent, "GET", undefined, signal),
    remove: (id: string, signal?: AbortSignal) =>
      call<void>("/" + encodeURIComponent(id), "DELETE", undefined, signal),
  };
}

export async function putFileGrant(
  grant: FileGrant,
  body: Blob,
  signal?: AbortSignal,
  transport: typeof fetch = fetch,
) {
  const response = await transport(grant.url, {
    method: "PUT",
    body,
    headers: grant.headers,
    signal,
    credentials: "omit",
    referrerPolicy: "no-referrer",
    redirect: "error",
  });
  if (!response.ok) throw new Error("File transfer failed");
  return response.headers.get("etag");
}
