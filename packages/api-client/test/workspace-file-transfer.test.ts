import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { transferWorkspaceFile } from "../src/workspace-file-transfer.ts";
import { createWorkspaceFilesAPI } from "../src/workspace-files.ts";

test("multipart retries a numbered part with a fresh grant, hashes the complete file and completes once", async () => {
  const file = new File(["abcdefgh"], "sample.webm", { type: "video/webm" });
  const parts: number[] = [];
  const sent: string[] = [];
  let completion = 0;
  const grant = { url: "https://storage.example.test/part", headers: {}, expiresAt: "2100-01-01T00:00:00Z" };
  const upload = { id: "intent", fileId: "file", status: "uploading", mode: "multipart" as const, partSize: 3 };
  const api = {
    ...createWorkspaceFilesAPI("space"),
    async create(input: { sha256: string }) {
      assert.equal(input.sha256, createHash("sha256").update("abcdefgh").digest("hex"));
      return upload;
    },
    async part(_id: string, n: number) {
      parts.push(n);
      return grant;
    },
    async complete(_id: string, items: { number: number; etag: string }[]) {
      completion++;
      assert.deepEqual(
        items.map((p) => p.number),
        [1, 2, 3],
      );
      return { ...upload, status: "ready" };
    },
    async cancel() {
      assert.fail("successful transfer cancelled");
    },
  };
  const send = async (_grant: typeof grant, b: Blob) => {
    sent.push(await b.text());
    if (sent.length === 2) throw new Error("interrupted");
    return "etag-" + sent.length;
  };
  await transferWorkspaceFile(api, file, new AbortController().signal, () => {}, send);
  assert.deepEqual(parts, [1, 2, 2, 3]);
  assert.deepEqual(sent, ["abc", "def", "def", "gh"]);
  assert.equal(completion, 1);
});
test("aborting a transfer cancels its owned multipart session and prevents publication", async () => {
  const c = new AbortController();
  let aborted = "";
  const upload = { id: "owned", fileId: "file", status: "uploading", mode: "multipart" as const, partSize: 2 };
  const api = {
    ...createWorkspaceFilesAPI("space"),
    async create() {
      return upload;
    },
    async part() {
      c.abort();
      throw c.signal.reason;
    },
    async cancel(id: string) {
      aborted = id;
    },
    async complete() {
      throw new Error("completed");
    },
  };
  await assert.rejects(
    transferWorkspaceFile(api, new File(["abcdef"], "sample.webm"), c.signal, () => {}),
    { name: "AbortError" },
  );
  assert.equal(aborted, "owned");
});
