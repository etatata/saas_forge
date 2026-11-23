import { AuthError, siteJSON } from "./auth.ts";
import type { components } from "./schema.d.ts";
export type Character = components["schemas"]["Character"];
export type CharacterInput = components["schemas"]["CharacterInput"];
export type AssetLicense = components["schemas"]["AssetLicense"];
export type LicenseInput = components["schemas"]["AssetLicenseInput"];
export type CharacterPage = components["schemas"]["CharacterPage"];
const root = (wid: string) => `/api/v1/workspaces/${encodeURIComponent(wid)}`;
const id = encodeURIComponent;
export const characterAPI = {
  list: async (wid: string, q: string, cursor: string, signal: AbortSignal) => {
    const params = new URLSearchParams(
      Object.entries({ q, cursor }).filter(([, v]) => v),
    );
    return (await siteJSON(
      "merchant",
      `${root(wid)}/characters${params.size ? `?${params}` : ""}`,
      "GET",
      undefined,
      {},
      signal,
    )) as CharacterPage;
  },
  get: async (wid: string, cid: string, signal: AbortSignal) =>
    (await siteJSON(
      "merchant",
      `${root(wid)}/characters/${id(cid)}`,
      "GET",
      undefined,
      {},
      signal,
    )) as Character,
  create: async (
    wid: string,
    input: CharacterInput,
    key: string,
    signal: AbortSignal,
  ) =>
    (await siteJSON(
      "merchant",
      `${root(wid)}/characters`,
      "POST",
      input,
      { "Idempotency-Key": key },
      signal,
    )) as Character,
  update: async (
    wid: string,
    cid: string,
    input: CharacterInput,
    key: string,
    signal: AbortSignal,
  ) =>
    (await siteJSON(
      "merchant",
      `${root(wid)}/characters/${id(cid)}/versions`,
      "POST",
      input,
      { "Idempotency-Key": key },
      signal,
    )) as Character,
  license: async (
    wid: string,
    input: LicenseInput,
    key: string,
    signal: AbortSignal,
  ) =>
    (await siteJSON(
      "merchant",
      `${root(wid)}/asset-licenses`,
      "POST",
      input,
      { "Idempotency-Key": key },
      signal,
    )) as AssetLicense,
  revoke: async (wid: string, lid: string, signal: AbortSignal) => {
    await siteJSON(
      "merchant",
      `${root(wid)}/asset-licenses/${id(lid)}/revoke`,
      "POST",
      undefined,
      {},
      signal,
    );
  },
};
export async function readCharacterFile(
  wid: string,
  cid: string,
  fid: string,
  signal: AbortSignal,
): Promise<Blob> {
  const response = await fetch(
    `${root(wid)}/characters/${id(cid)}/files/${id(fid)}/preview`,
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
