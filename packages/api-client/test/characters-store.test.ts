import { test } from "node:test";
import assert from "node:assert/strict";
import { AuthError } from "../src/auth.ts";
import { CharactersStore } from "../src/characters-store.ts";
import type { AssetLicense, Character } from "../src/characters.ts";
const license: AssetLicense = {
  id: "l1",
  subjectType: "character",
  subjectId: "c1",
  rightsBasis: "self_owned",
  purpose: "marketing",
  scope: "workspace",
  region: "CN",
  startsAt: "2026-11-01T00:00:00Z",
  expiresAt: "2027-06-30T00:00:00Z",
  status: "active",
  state: "valid",
  evidenceRef: "合同-001",
  revokedAt: null,
  createdAt: "2026-11-01T00:00:00Z",
};
const character: Character = {
  id: "c1",
  name: "店员小岚",
  revision: "1",
  currentVersion: {
    id: "cv1",
    revision: "1",
    name: "店员小岚",
    imageFileVersionId: "img1",
    voiceFileVersionId: null,
    createdAt: "2026-11-01T00:00:00Z",
  },
  licenses: [],
};
const draft = {
  name: "店员小岚",
  imageFileVersionId: "img1",
  voiceFileVersionId: null,
};
test("failed creation keeps the retry key; success replaces the list entry", async () => {
  const keys: string[] = [];
  let fail = true;
  const store = new CharactersStore("w1", {
    list: async () => ({ items: [], nextCursor: null }),
    get: async () => character,
    create: async (_w, input, key) => {
      keys.push(key);
      if (fail) throw new TypeError("network down");
      assert.equal(input.name, "店员小岚");
      return character;
    },
  });
  await store.load();
  assert.equal(await store.save(draft), false);
  assert.equal(store.snapshot().error, "network down");
  fail = false;
  assert.equal(await store.save(draft), true);
  assert.equal(keys[0], keys[1]);
  assert.deepEqual(
    store.snapshot().items.map((c) => c.id),
    ["c1"],
  );
  assert.equal(store.snapshot().character?.id, "c1");
});
test("editing sends the base revision and reports conflicts without discarding the selection", async () => {
  const revisions: (string | undefined)[] = [];
  const store = new CharactersStore("w1", {
    get: async () => character,
    update: async (_w, _c, input) => {
      revisions.push(input.expectedRevision);
      throw new AuthError("CONFLICT");
    },
  });
  await store.select("c1");
  assert.equal(await store.save({ ...draft, name: "小岚" }), false);
  assert.deepEqual(revisions, ["1"]);
  assert.match(store.snapshot().error, /已被他人更新/);
  assert.equal(store.snapshot().character?.revision, "1");
  assert.equal(store.snapshot().denied, false);
});
test("a new version keeps showing the character's licenses", async () => {
  const licensed = { ...character, licenses: [license] };
  let saved = false;
  const store = new CharactersStore("w1", {
    get: async () =>
      saved ? { ...licensed, revision: "2", currentVersion: { ...character.currentVersion, id: "cv2", revision: "2", imageFileVersionId: "img2" } } : licensed,
    update: async () => {
      saved = true;
      return { ...character, revision: "2", licenses: [] };
    },
  });
  await store.select("c1");
  assert.equal(await store.save({ ...draft, imageFileVersionId: "img2" }), true);
  assert.equal(store.snapshot().character?.revision, "2");
  assert.equal(store.snapshot().character?.licenses.length, 1);
  assert.equal(store.snapshot().items[0].licenses.length, 1);
  assert.equal(store.snapshot().notice, "已保存为版本 2。");
});
test("license registration fixes purpose and scope and refreshes the character", async () => {
  const sent: unknown[] = [];
  const store = new CharactersStore("w1", {
    get: async () => ({ ...character, licenses: sent.length ? [license] : [] }),
    license: async (_w, input) => {
      sent.push(input);
      return license;
    },
  });
  await store.select("c1");
  assert.equal(
    await store.license({
      subjectType: "character",
      rightsBasis: "self_owned",
      region: " CN ",
      startsAt: "2026-11-01T00:00",
      expiresAt: "2027-06-30T00:00",
      evidenceRef: " 合同-001 ",
    }),
    true,
  );
  const input = sent[0] as Record<string, string>;
  assert.equal(input.purpose, "marketing");
  assert.equal(input.scope, "workspace");
  assert.equal(input.region, "CN");
  assert.equal(input.evidenceRef, "合同-001");
  assert.match(input.startsAt, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
  assert.equal(store.snapshot().character?.licenses.length, 1);
});
test("revocation refreshes state and a lost session locks the page", async () => {
  let revoked = false;
  const store = new CharactersStore("w1", {
    get: async () => ({
      ...character,
      licenses: [
        revoked ? { ...license, status: "revoked", state: "revoked" } : license,
      ],
    }),
    revoke: async () => {
      revoked = true;
    },
    list: async () => {
      throw new AuthError("UNAUTHENTICATED");
    },
  });
  await store.select("c1");
  assert.equal(await store.revoke("l1"), true);
  assert.equal(store.snapshot().character?.licenses[0].state, "revoked");
  await store.load();
  assert.equal(store.snapshot().denied, true);
  assert.equal(store.snapshot().character, null);
});
