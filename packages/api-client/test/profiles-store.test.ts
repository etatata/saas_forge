import { test } from "node:test";
import assert from "node:assert/strict";
import { AuthError } from "../src/auth.ts";
import { ProfilesStore } from "../src/profiles-store.ts";
import type {
  AssetProfile,
  ProfileVersion,
  AdoptionPreview,
} from "../src/profiles.ts";
const version: ProfileVersion = {
  id: "v1",
  profileId: "p1",
  revision: "1",
  schemaVersion: 2,
  data: { name: "咖啡", price: "10", currency: "CNY" },
  files: [],
};
const profile: AssetProfile = {
  id: "p1",
  workspaceId: "w1",
  kind: "product",
  name: "咖啡",
  revision: "1",
  currentVersion: version,
};
const page = { items: [profile], nextCursor: null };
const overrides = {
  list: async () => page,
  versions: async () => ({ items: [version], nextCursor: null }),
};
test("unconfigured asset service reports availability, retains access and supports retry", async () => {
  let unavailable = true;
  const store = new ProfilesStore("w1", "product", {
    list: async () => {
      if (unavailable) throw new AuthError("ASSET_VALIDATION_UNAVAILABLE");
      return page;
    },
  });
  await store.load();
  assert.equal(store.snapshot().denied, false);
  assert.match(store.snapshot().error, /服务未配置或暂不可用/);
  assert.doesNotMatch(store.snapshot().error, /空间不存在|无权访问/);
  unavailable = false;
  await store.load();
  assert.equal(store.snapshot().error, "");
  assert.deepEqual(store.snapshot().items, [profile]);
});
test("failed saves preserve draft, base revision and retry key; explicit refresh never discards edits", async () => {
  const calls: { key: string; revision: string }[] = [];
  let fail = true;
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    save: async (_w, _p, input, key) => {
      calls.push({ key, revision: input.expectedRevision });
      if (fail) throw new AuthError("CONFLICT");
      return { ...version, id: "v2", revision: "2", data: input.data };
    },
  });
  await store.load();
  await store.select(profile);
  store.edit({ price: "12" });
  await store.save();
  assert.equal(store.snapshot().draft.price, "12");
  assert.equal(store.snapshot().profile?.revision, "1");
  await store.load();
  assert.equal(store.snapshot().draft.price, "12");
  assert.equal(store.snapshot().dirty, true);
  fail = false;
  await store.save();
  assert.equal(calls[0].key, calls[1].key);
  assert.equal(calls[1].revision, "1");
  assert.equal(store.snapshot().profile?.revision, "2");
  assert.equal(store.snapshot().dirty, false);
});
test("late searches cannot restore results from an older filter", async () => {
  let resolve!: (p: typeof page) => void;
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    list: async (_w, _k, q) =>
      q === "old"
        ? new Promise((r) => {
            resolve = r;
          })
        : { items: [], nextCursor: null },
  });
  const old = store.load("old");
  await store.load("new");
  resolve(page);
  await old;
  assert.deepEqual(store.snapshot().items, []);
});
test("creation retry reuses profile receipt and version intent after response loss", async () => {
  const created: string[] = [];
  const saved: string[] = [];
  let fail = true;
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    create: async (_w, _k, _n, key) => {
      created.push(key);
      if (fail) {
        fail = false;
        throw Error("response lost");
      }
      return { ...profile, revision: "0", currentVersion: null };
    },
    save: async (_w, _p, input, key) => {
      saved.push(key);
      return { ...version, data: input.data };
    },
  });
  store.newProfile();
  store.edit({ name: "茶" });
  await store.save();
  await store.save();
  assert.equal(created.length, 2);
  assert.equal(created[0], created[1]);
  assert.equal(saved.length, 1);
});
test("adoption retries keep the exact preview and key; mutation requires explicit consent", async () => {
  const calls: string[] = [];
  let fail = true;
  const project = {
    id: "project",
    name: "活动",
    revision: "0",
    confirmationRequired: false,
    requiredConfirmations: [],
    selections: [],
  };
  const preview: AdoptionPreview = {
    projectRevision: "0",
    previousSnapshotId: "",
    target: version,
    previous: null,
    fields: [],
    filesChanged: false,
    requiredConfirmations: ["storyboard"],
  };
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    project: async () => project,
    history: async () => ({ items: [], nextCursor: null }),
    compare: async () => preview,
    adopt: async (_w, input, key) => {
      calls.push(key);
      assert.equal(input.confirmChanges, true);
      if (fail) {
        fail = false;
        throw Error("lost");
      }
      return {
        id: "snap",
        workspaceId: "w1",
        projectRef: "project",
        projectRevision: "1",
        profileId: "p1",
        profileVersionId: "v1",
        data: version.data,
        files: [],
      };
    },
  });
  await store.select(profile);
  await store.selectProject("project");
  await store.compare();
  await store.adopt(false);
  assert.equal(calls.length, 0);
  await store.adopt(true);
  assert.equal(store.snapshot().preview?.target.id, "v1");
  await store.adopt(true);
  assert.equal(calls[0], calls[1]);
  assert.doesNotMatch(store.snapshot().notice, /授权|报价/);
});
test("authorization failure clears private data and draft", async () => {
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    list: async () => {
      throw new AuthError("UNAUTHENTICATED");
    },
  });
  await store.select(profile);
  store.edit({ price: "12" });
  await store.load();
  assert.equal(store.snapshot().profile, null);
  assert.equal(store.snapshot().draft.name, "");
  assert.deepEqual(store.snapshot().items, []);
});
test("historical versions open as strict drafts without unknown keys or inferred currency", async () => {
  let sent: Record<string, unknown> | undefined;
  const legacy = {
    ...version,
    schemaVersion: 1,
    data: { name: "旧咖啡", price: 28, origin: { city: "云南" } },
  } as unknown as ProfileVersion;
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    versions: async () => ({ items: [legacy], nextCursor: null }),
    save: async (_w, _p, input) => {
      sent = input.data;
      return { ...version, id: "v2", revision: "2", data: input.data };
    },
  });
  await store.select({ ...profile, currentVersion: legacy });
  assert.deepEqual(store.snapshot().draft, { name: "咖啡", price: "28" });
  assert.match(store.snapshot().notice, /未识别的字段/);
  assert.match(store.snapshot().notice, /选择 CNY/);
  store.edit({ currency: "CNY" });
  await store.save();
  assert.deepEqual(sent, { name: "咖啡", price: "28", currency: "CNY" });
});
test("a missing resource during an action keeps local edits", async () => {
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    save: async () => {
      throw new AuthError("NOT_FOUND");
    },
  });
  await store.select(profile);
  store.edit({ price: "12" });
  await store.save();
  assert.equal(store.snapshot().denied, false);
  assert.equal(store.snapshot().draft.price, "12");
  assert.equal(store.snapshot().dirty, true);
  assert.match(store.snapshot().error, /本地修改仍保留/);
});
test("rebase advances only the base revision and keeps local fields and files", async () => {
  const revisions: string[] = [];
  const file = { role: "image" as const, fileVersionId: "fv1" };
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    profile: async () => ({
      ...profile,
      revision: "3",
      currentVersion: { ...version, revision: "3", data: { name: "别人改的" } },
    }),
    save: async (_w, _p, input) => {
      revisions.push(input.expectedRevision);
      if (revisions.length === 1) throw new AuthError("CONFLICT");
      return { ...version, id: "v4", revision: "4", data: input.data };
    },
  });
  await store.select(profile);
  store.edit({ price: "12" });
  store.setFiles([file]);
  await store.save();
  await store.rebase();
  assert.equal(store.snapshot().profile?.revision, "3");
  assert.equal(store.snapshot().draft.price, "12");
  assert.deepEqual(store.snapshot().files, [file]);
  assert.equal(store.snapshot().dirty, true);
  await store.save();
  assert.deepEqual(revisions, ["1", "3"]);
});
test("editing after failed first version preserves the created profile identity", async () => {
  let creates = 0,
    saves = 0;
  const store = new ProfilesStore("w1", "product", {
    ...overrides,
    create: async () => {
      creates++;
      return { ...profile, revision: "0", currentVersion: null };
    },
    save: async (_w, _p, input) => {
      saves++;
      if (saves === 1) throw new AuthError("INVALID_INPUT");
      return { ...version, data: input.data };
    },
  });
  store.newProfile();
  store.edit({ name: "茶", price: "12" });
  await store.save();
  store.edit({ currency: "CNY" });
  await store.save();
  assert.equal(creates, 1);
  assert.equal(saves, 2);
  assert.equal(store.snapshot().profile?.id, "p1");
});

test('project-operation 404 clears quote hints and adoption context while retaining the profile draft', async()=>{
 for(const operation of ['compare','adopt'] as const){
  let denied=false
  const review={status:'checked' as const,scopes:[{requestId:'request',videoTaskId:'task',stage:'script',kind:'stage' as const,quoteId:'quote',projectRevision:'0',reasons:['project_revision' as const]}]}
  const project={id:'project',name:'项目',revision:'0',confirmationRequired:true,requiredConfirmations:['quote' as const],selections:[],quoteReview:review}
  const preview:AdoptionPreview={projectRevision:'0',previousSnapshotId:'',target:version,previous:null,fields:[],filesChanged:false,requiredConfirmations:['quote'],quoteReview:review}
  const store=new ProfilesStore('w1','product',{...overrides,project:async()=>project,history:async()=>({items:[],nextCursor:null}),compare:async()=>{if(denied)throw new AuthError('NOT_FOUND');return preview},adopt:async()=>{throw new AuthError('NOT_FOUND')}})
  await store.select(profile);await store.selectProject('project');await store.compare()
  assert.equal(store.snapshot().preview?.quoteReview?.scopes.length,1)
  denied=true
  if(operation==='compare')await store.compare();else await store.adopt(true)
  assert.equal(store.snapshot().project,null,operation)
  assert.equal(store.snapshot().preview,null,operation)
  assert.deepEqual(store.snapshot().history,[])
  assert.equal(store.snapshot().draft.name,'咖啡')
 }
})

test('quote-query failure removes checked adoption conclusions while preserving an unknown adoption action',async()=>{
 for(const operation of ['compare','post-adoption-read'] as const){
  let fail=false;const actionKeys:string[]=[]
  const review={status:'checked' as const,scopes:[]}
  const project={id:'project',name:'项目',revision:'0',confirmationRequired:false,requiredConfirmations:[],selections:[],quoteReview:review}
  const preview:AdoptionPreview={projectRevision:'0',previousSnapshotId:'',target:version,previous:null,fields:[],filesChanged:false,requiredConfirmations:[],quoteReview:review}
  const store=new ProfilesStore('w1','product',{...overrides,
   project:async()=>{if(fail)throw new AuthError('ASSET_VALIDATION_UNAVAILABLE');return project},
   history:async()=>({items:[],nextCursor:null}),
   compare:async()=>{if(fail)throw new AuthError('ASSET_VALIDATION_UNAVAILABLE');return preview},
   adopt:async(_w,input,key)=>{actionKeys.push(key);fail=true;return {id:'snapshot',workspaceId:'w1',projectRef:input.projectRef,projectRevision:'1',profileId:'p1',profileVersionId:'v1',data:version.data,files:[]}},
  })
  await store.select(profile);await store.selectProject('project');await store.compare()
  if(operation==='compare'){fail=true;await store.compare()}else await store.adopt(true)
  assert.equal(store.snapshot().preview?.quoteReview,undefined,operation)
  assert.equal(store.snapshot().project?.quoteReview,undefined,operation)
  assert.equal(store.snapshot().draft.name,'咖啡')
  assert.ok(store.snapshot().error)
  if(operation==='post-adoption-read'){
   // Rechecking the committed action must retain its original key even though
   // its follow-up project query failed; it cannot become a new adoption.
   fail=false;await store.adopt(true)
   assert.equal(actionKeys.length,2)
   assert.equal(actionKeys[1],actionKeys[0])
  }
 }
})
