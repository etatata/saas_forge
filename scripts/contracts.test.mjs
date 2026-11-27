import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { bundleOpenAPI } from "./bundle-openapi.mjs";

async function fixture(t) {
  const directory = await mkdtemp(join(tmpdir(), "saasforge-contract-test-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const source = join(directory, "root.yaml");
  const output = join(directory, "openapi.yaml");
  await writeFile(source, "openapi: 3.1.0\ninfo:\n  title: Local fixture\n  version: 1.0.0\npaths: {}\ncomponents:\n  schemas:\n    Item:\n      $ref: './item.yaml'\n");
  await writeFile(join(directory, "item.yaml"), "type: string\nminLength: 1\n");
  return { directory, source, output, quiet: true };
}

test("bundle contains resolved source definitions and check never rewrites it", async (t) => {
  const options = await fixture(t);
  await bundleOpenAPI(options);
  const original = await readFile(options.output, "utf8");
  assert.match(original, /minLength: 1/);
  assert.doesNotMatch(original, /\.\/item\.yaml/);
  await bundleOpenAPI({ ...options, check: true });
  await writeFile(options.output, original + "# 手工改动\n");
  await assert.rejects(bundleOpenAPI({ ...options, check: true }), /bundle.*stale/i);
  assert.equal(await readFile(options.output, "utf8"), original + "# 手工改动\n");
});

test("source changes make the old bundle stale", async (t) => {
  const options = await fixture(t);
  await bundleOpenAPI(options);
  await writeFile(join(options.directory, "item.yaml"), "type: string\nminLength: 2\n");
  await assert.rejects(bundleOpenAPI({ ...options, check: true }), /bundle.*stale/i);
  await bundleOpenAPI(options);
  assert.match(await readFile(options.output, "utf8"), /minLength: 2/);
});

test("unresolved references fail without replacing an existing bundle", async (t) => {
  const options = await fixture(t);
  await bundleOpenAPI(options);
  const original = await readFile(options.output, "utf8");
  await rm(join(options.directory, "item.yaml"));
  await assert.rejects(bundleOpenAPI(options), /Redocly bundle failed/);
  assert.equal(await readFile(options.output, "utf8"), original);
});
