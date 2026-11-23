import { AuthError, siteJSON } from "./auth.ts";
import type { components } from "./schema.d.ts";
export type SystemAsset = components["schemas"]["SystemAsset"];
export type SystemAssetKind = components["schemas"]["SystemAssetKind"];
export type SystemAssetPage = components["schemas"]["SystemAssetPage"];
export type SystemAssetSelectionInput =
  components["schemas"]["SystemAssetSelectionInput"];
export type SystemAssetReference = components["schemas"]["SystemAssetReference"];
export type ProjectSystemAsset = components["schemas"]["ProjectSystemAsset"];
export type ProjectSystemAssets = components["schemas"]["ProjectSystemAssets"];
export type SystemAssetQuery = {
  kind: SystemAssetKind | "";
  q: string;
  cursor: string;
};
const root = (wid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}`;
const id = encodeURIComponent;
export const systemAssetAPI = {
  list: async (wid: string, query: SystemAssetQuery, signal: AbortSignal) => {
    const params = new URLSearchParams(
      Object.entries(query).filter(([, v]) => v),
    );
    return (await siteJSON(
      "merchant",
      `${root(wid)}/system-assets${params.size ? `?${params}` : ""}`,
      "GET",
      undefined,
      {},
      signal,
    )) as SystemAssetPage;
  },
  select: async (
    wid: string,
    asset: string,
    input: SystemAssetSelectionInput,
    signal: AbortSignal,
  ) => {
    let status = 0;
    const reference = (await siteJSON(
      "merchant",
      `${root(wid)}/system-assets/${id(asset)}/selections`,
      "POST",
      input,
      {},
      signal,
      async (url, init) => {
        const response = await fetch(url, init);
        status = response.status;
        return response;
      },
    )) as SystemAssetReference;
    return { reference, created: status === 201 };
  },
  references: async (wid: string, project: string, signal: AbortSignal) =>
    (await siteJSON(
      "merchant",
      `${root(wid)}/projects/${id(project)}/system-assets`,
      "GET",
      undefined,
      {},
      signal,
    )) as ProjectSystemAssets,
};
export async function readSystemAssetPreview(
  wid: string,
  asset: string,
  signal: AbortSignal,
): Promise<Blob> {
  const response = await fetch(
    `${root(wid)}/system-assets/${id(asset)}/preview`,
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
