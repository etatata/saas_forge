import assert from "node:assert/strict";
import test from "node:test";
import { createWorkspaceFilesAPI, putFileGrant } from "../src/workspace-files.ts";

test("file intent and access bind the workspace and file, with CSRF confined to the application", async () => {
  const calls: { url: string; options?: RequestInit }[] = [];
  const transport: typeof fetch = async (url, options) => {
    calls.push({ url: String(url), options });
    return Response.json(String(url).endsWith("/csrf") ? { csrfToken: "test" } : {});
  };
  const api = createWorkspaceFilesAPI("space/a", transport);
  await api.create({ name: "upload.txt", size: 3, contentType: "text/plain", sha256: "a".repeat(64) }, "once");
  await api.access("file/a", "preview");
  assert.equal(calls[1].url, "/api/v1/workspaces/space%2Fa/files/uploads");
  assert.equal(new Headers(calls[1].options?.headers).get("X-CSRF-Token"), "test");
  assert.equal(new Headers(calls[1].options?.headers).get("Idempotency-Key"), "once");
  assert.equal(calls[2].url, "/api/v1/workspaces/space%2Fa/files/file%2Fa/access?intent=preview");
  await putFileGrant(
    {
      url: "https://storage.example.test/upload",
      headers: { "x-signed-header": "one" },
      expiresAt: "2100-01-01T00:00:00Z",
    },
    new Blob(["abc"]),
    undefined,
    transport,
  );
  assert.equal(calls[3].options?.credentials, "omit");
  assert.equal(calls[3].options?.method, "PUT");
  assert.deepEqual(calls[3].options?.headers, { "x-signed-header": "one" });
});
