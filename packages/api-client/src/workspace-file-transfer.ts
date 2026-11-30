import { sha256 } from "@noble/hashes/sha2";
import { bytesToHex } from "@noble/hashes/utils";
import { AuthError } from "./auth.ts";
import { createWorkspaceFilesAPI, putFileGrant, type FileUpload } from "./workspace-files.ts";

type FileAPI = ReturnType<typeof createWorkspaceFilesAPI>;

async function fingerprint(file: Blob, signal: AbortSignal) {
  const hash = sha256.create();
  for (let start = 0; start < file.size; start += 1024 * 1024) {
    signal.throwIfAborted();
    hash.update(new Uint8Array(await file.slice(start, start + 1024 * 1024).arrayBuffer()));
  }
  return bytesToHex(hash.digest());
}

async function uploadPart(
  api: FileAPI,
  id: string,
  number: number,
  chunk: Blob,
  signal: AbortSignal,
  send: typeof putFileGrant,
) {
  for (let attempt = 1; ; attempt++) {
    signal.throwIfAborted();
    const grant = await api.part(id, number, signal);
    try {
      const etag = await send(grant, chunk, signal);
      if (!etag) throw new Error("Missing part receipt");
      return { number, etag };
    } catch (error) {
      if (attempt >= 3 || signal.aborted) throw error;
    }
  }
}

export async function transferWorkspaceFile(
  api: FileAPI,
  file: File,
  signal: AbortSignal,
  onProgress: (percent: number) => void,
  send: typeof putFileGrant = putFileGrant,
) {
  const sha256 = await fingerprint(file, signal);
  signal.throwIfAborted();
  const session = await api.create(
    { name: file.name, size: file.size, contentType: file.type || "application/octet-stream", sha256 },
    crypto.randomUUID(),
    signal,
  );
  let finalized = false;
  try {
    const parts = [];
    if (session.mode === "multipart") {
      const size = session.partSize;
      if (!size || !Number.isSafeInteger(size) || size <= 0) throw new Error("Invalid part size");
      for (let start = 0; start < file.size; start += size) {
        parts.push(
          await uploadPart(api, session.id, parts.length + 1, file.slice(start, start + size), signal, send),
        );
        onProgress(Math.floor((95 * Math.min(start + size, file.size)) / file.size));
      }
    } else {
      if (!session.grant) throw new Error("Missing transfer grant");
      await send(session.grant, file, signal);
      onProgress(95);
    }
    signal.throwIfAborted();
    let receipt: FileUpload = await api.complete(session.id, parts, signal);
    finalized = true;
    while (receipt.status === "processing") {
      await new Promise((resolve) => setTimeout(resolve, 750));
      signal.throwIfAborted();
      receipt = await api.status(session.id, signal);
    }
    if (receipt.status !== "ready") throw new AuthError("FILE_INTEGRITY");
    onProgress(100);
    return receipt;
  } finally {
    if (!finalized) await api.cancel(session.id).catch(() => {});
  }
}
