import { AuthError, siteJSON } from "./auth.ts";
import type { components } from "./schema.d.ts";
export type AssetProfile = components["schemas"]["AssetProfile"];
export type ProfileKind = AssetProfile["kind"];
export type ProfileData = components["schemas"]["AssetProfileData"];
export type ProfileFile = components["schemas"]["AssetProfileFile"];
export type ProfileVersion = components["schemas"]["AssetProfileVersion"];
export type ProfileSnapshot = components["schemas"]["AssetProfileSnapshot"];
export type ProfileProject = components["schemas"]["ProfileProject"];
export type AdoptionPreview = components["schemas"]["ProfileAdoptionPreview"];
export type AdoptionInput = components["schemas"]["ProfileAdoptionInput"];
export type VersionInput = components["schemas"]["AssetProfileVersionInput"];
export type Page<T> = { items: T[]; nextCursor: string | null };
const root = (wid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}`;
const id = encodeURIComponent;
async function get<T>(
  path: string,
  signal: AbortSignal,
  query: Record<string, string> = {},
): Promise<T> {
  const params = new URLSearchParams(
    Object.entries(query).filter(([, v]) => v),
  );
  return (await siteJSON(
    "merchant",
    `${path}${params.size ? `?${params}` : ""}`,
    "GET",
    undefined,
    {},
    signal,
  )) as T;
}
async function post<T>(
  path: string,
  input: unknown,
  key: string,
  signal: AbortSignal,
): Promise<T> {
  return (await siteJSON(
    "merchant",
    path,
    "POST",
    input,
    { "Idempotency-Key": key },
    signal,
  )) as T;
}
export const profileAPI = {
  list: (
    wid: string,
    kind: ProfileKind,
    q: string,
    cursor: string,
    signal: AbortSignal,
  ) =>
    get<Page<AssetProfile>>(`${root(wid)}/asset-profiles`, signal, {
      kind,
      q,
      cursor,
    }),
  profile: (wid: string, pid: string, signal: AbortSignal) =>
    get<AssetProfile>(`${root(wid)}/asset-profiles/${id(pid)}`, signal),
  create: (
    wid: string,
    kind: ProfileKind,
    name: string,
    key: string,
    signal: AbortSignal,
  ) =>
    post<AssetProfile>(
      `${root(wid)}/asset-profiles`,
      { kind, name },
      key,
      signal,
    ),
  save: (
    wid: string,
    pid: string,
    input: VersionInput,
    key: string,
    signal: AbortSignal,
  ) =>
    post<ProfileVersion>(
      `${root(wid)}/asset-profiles/${id(pid)}/versions`,
      input,
      key,
      signal,
    ),
  versions: (wid: string, pid: string, cursor: string, signal: AbortSignal) =>
    get<Page<ProfileVersion>>(
      `${root(wid)}/asset-profiles/${id(pid)}/versions`,
      signal,
      { cursor },
    ),
  projects: (wid: string, cursor: string, signal: AbortSignal) =>
    get<Page<ProfileProject>>(`${root(wid)}/projects`, signal, { cursor }),
  project: (wid: string, project: string, signal: AbortSignal) =>
    get<ProfileProject>(`${root(wid)}/projects/${id(project)}`, signal),
  createProject: (
    wid: string,
    name: string,
    key: string,
    signal: AbortSignal,
  ) => post<ProfileProject>(`${root(wid)}/projects`, { name }, key, signal),
  history: (
    wid: string,
    project: string,
    cursor: string,
    signal: AbortSignal,
  ) =>
    get<Page<ProfileSnapshot>>(
      `${root(wid)}/projects/${id(project)}/profile-snapshots`,
      signal,
      { cursor },
    ),
  compare: (
    wid: string,
    project: string,
    pid: string,
    vid: string,
    signal: AbortSignal,
  ) =>
    get<AdoptionPreview>(
      `${root(wid)}/projects/${id(project)}/profile-diff`,
      signal,
      { profileId: pid, versionId: vid },
    ),
  adopt: (
    wid: string,
    input: AdoptionInput,
    key: string,
    signal: AbortSignal,
  ) =>
    post<ProfileSnapshot>(`${root(wid)}/asset-snapshots`, input, key, signal),
};
export async function readProfileImage(
  wid: string,
  pid: string,
  vid: string,
  fid: string,
  signal: AbortSignal,
): Promise<Blob> {
  const response = await fetch(
    `${root(wid)}/asset-profiles/${id(pid)}/versions/${id(vid)}/files/${id(fid)}/preview`,
    {
      credentials: "same-origin",
      cache: "no-store",
      referrerPolicy: "origin",
      signal,
    },
  );
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    throw new AuthError(error?.code ?? "SERVICE_UNAVAILABLE");
  }
  return response.blob();
}
