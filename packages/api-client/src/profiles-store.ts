import { AuthError } from "./auth.ts";
import {
  profileAPI,
  type AssetProfile,
  type ProfileKind,
  type ProfileData,
  type ProfileFile,
  type ProfileVersion,
  type ProfileProject,
  type ProfileSnapshot,
  type AdoptionPreview,
  type VersionInput,
  type AdoptionInput,
} from "./profiles.ts";
type API = typeof profileAPI;
type State = {
  items: AssetProfile[];
  nextCursor: string | null;
  profile: AssetProfile | null;
  draft: ProfileData;
  files: ProfileFile[];
  dirty: boolean;
  versions: ProfileVersion[];
  versionsCursor: string | null;
  viewing: ProfileVersion | null;
  project: ProfileProject | null;
  history: ProfileSnapshot[];
  historyCursor: string | null;
  preview: AdoptionPreview | null;
  pending: boolean;
  error: string;
  notice: string;
  denied: boolean;
};
const initial = (): State => ({
  items: [],
  nextCursor: null,
  profile: null,
  draft: { name: "" },
  files: [],
  dirty: false,
  versions: [],
  versionsCursor: null,
  viewing: null,
  project: null,
  history: [],
  historyCursor: null,
  preview: null,
  pending: false,
  error: "",
  notice: "",
  denied: false,
});
const textFields = new Set([
  "price",
  "description",
  "sellingPoints",
  "address",
  "openingHours",
  "features",
  "salesStatus",
  "brandId",
  "brandColor",
]);
// Historical (schemaVersion 1) data may carry keys the strict version input rejects;
// currency is never inferred.
function draftFrom(data: Record<string, unknown> | undefined, name: string) {
  const draft: Record<string, unknown> = { name };
  let dropped = false;
  for (const [k, v] of Object.entries(data ?? {})) {
    if (k === "name") continue;
    if (
      textFields.has(k) &&
      (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)))
    )
      draft[k] = String(v);
    else if (k === "currency" && v === "CNY") draft[k] = v;
    else if (k === "promotionEndsAt" && typeof v === "string" && Number.isFinite(Date.parse(v)))
      draft[k] = v;
    else if (
      k === "storeIds" &&
      Array.isArray(v) &&
      v.every((s) => typeof s === "string")
    )
      draft[k] = [...v];
    else dropped = true;
  }
  return { draft: draft as ProfileData, dropped };
}
export class ProfilesStore {
  private state = initial();
  private listeners = new Set<() => void>();
  private api: API;
  private generation = 0;
  private request?: AbortController;
  private query = "";
  private mutating = false;
  private creation?: { name: string; key: string };
  private saveIntent?: {
    fingerprint: string;
    createKey: string;
    versionKey: string;
    created?: AssetProfile;
    input: VersionInput;
  };
  private adoptIntent?: {
    fingerprint: string;
    key: string;
    input: AdoptionInput;
  };
  private wid: string;
  private kind: ProfileKind;
  constructor(wid: string, kind: ProfileKind, api: Partial<API> = {}) {
    this.wid = wid;
    this.kind = kind;
    this.api = { ...profileAPI, ...api };
  }
  snapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  private update(patch: Partial<State>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((f) => f());
  }
  private begin() {
    this.request?.abort();
    this.request = new AbortController();
    const generation = ++this.generation;
    this.update({ pending: true, error: "", notice: "" });
    return { generation, signal: this.request.signal };
  }
  private async run(
    action: (signal: AbortSignal, current: () => boolean) => Promise<void>,
    projectOperation = false,
  ) {
    if (this.state.pending || this.state.denied) return;
    this.mutating = true;
    const { generation, signal } = this.begin();
    const current = () => generation === this.generation;
    try {
      await action(signal, current);
    } catch (error) {
      if (current()) {
        if (projectOperation && error instanceof AuthError && error.code === "NOT_FOUND") {
          this.adoptIntent = undefined;
          this.update({project:null,preview:null,history:[],historyCursor:null});
        } else if (projectOperation) {
          // Keep an uncertain adoption's exact action identity, but never reuse
          // an older successful quote check after its fresh query failed.
          this.update({
            project:this.state.project?{...this.state.project,quoteReview:undefined}:null,
            preview:this.state.preview?{...this.state.preview,quoteReview:undefined}:null,
          });
        }
        // A missing profile, version or project must not discard local edits; the
        // list reload still turns a workspace-level NOT_FOUND into a denial.
        if (
          error instanceof AuthError &&
          ["UNAUTHENTICATED", "FORBIDDEN"].includes(error.code)
        ) {
          this.saveIntent = undefined;
          this.creation = undefined;
          this.adoptIntent = undefined;
          this.state = { ...initial(), denied: true };
        }
        this.update({
          error:
            error instanceof AuthError &&
            error.code === "ASSET_VALIDATION_UNAVAILABLE"
              ? "资料服务未配置或暂不可用。"
              : error instanceof AuthError && error.code === "INVALID_INPUT"
                ? "请检查资料：名称必填，售价须为非负十进制并选择 CNY，图片须为当前空间的就绪版本。"
                : error instanceof AuthError && error.code === "NOT_FOUND"
                  ? "资料、版本或项目不存在或已不可访问。本地修改仍保留，请刷新列表后核对。"
                  : error instanceof Error
                    ? error.message
                    : "操作失败，请重试。",
        });
      }
    } finally {
      if (current()) {
        this.mutating = false;
        this.update({ pending: false });
      }
    }
  }
  async load(query = this.query) {
    this.query = query;
    // Searches supersede searches; mutations remain explicit and cannot be cancelled by refresh.
    if (this.mutating || this.state.denied) return;
    const { generation, signal } = this.begin();
    try {
      const page = await this.api.list(this.wid, this.kind, query, "", signal);
      if (generation === this.generation)
        this.update({ items: page.items, nextCursor: page.nextCursor });
    } catch (error) {
      if (generation === this.generation) {
        if (
          error instanceof AuthError &&
          ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
        ) {
          this.state = { ...initial(), denied: true };
          this.saveIntent = undefined;
          this.creation = undefined;
          this.adoptIntent = undefined;
        }
        this.update({
          error: error instanceof Error ? error.message : "资料加载失败",
        });
      }
    } finally {
      if (generation === this.generation) this.update({ pending: false });
    }
  }
  async more() {
    if (!this.state.nextCursor) return;
    const cursor = this.state.nextCursor;
    await this.run(async (signal, current) => {
      const page = await this.api.list(
        this.wid,
        this.kind,
        this.query,
        cursor,
        signal,
      );
      if (current())
        this.update({
          items: [...this.state.items, ...page.items],
          nextCursor: page.nextCursor,
        });
    });
  }
  newProfile() {
    if (this.state.pending || this.state.denied) return;
    this.creation = undefined;
    this.saveIntent = undefined;
    this.adoptIntent = undefined;
    this.update({
      profile: null,
      draft: { name: "" },
      files: [],
      dirty: false,
      versions: [],
      versionsCursor: null,
      viewing: null,
      preview: null,
      error: "",
      notice: "",
    });
  }
  async select(profile: AssetProfile) {
    if (this.state.pending || this.state.denied) return;
    this.saveIntent = undefined;
    this.creation = undefined;
    this.adoptIntent = undefined;
    const { draft, dropped } = draftFrom(
      profile.currentVersion?.data,
      profile.name,
    );
    const notices = [
      dropped ? "当前版本含历史格式字段，未识别的字段不会带入新版本。" : "",
      draft.price && !draft.currency
        ? "历史售价未标注币种，保存前请选择 CNY。"
        : "",
    ].filter(Boolean);
    this.update({
      profile,
      draft,
      files: [...(profile.currentVersion?.files ?? [])],
      dirty: false,
      viewing: profile.currentVersion,
      versions: [],
      versionsCursor: null,
      preview: null,
    });
    const notice = notices.join(" ");
    await this.run(async (signal, current) => {
      const page = await this.api.versions(this.wid, profile.id, "", signal);
      if (current())
        this.update({
          versions: page.items,
          versionsCursor: page.nextCursor,
          notice,
        });
    });
  }
  edit(fields: Partial<ProfileData>) {
    if (this.state.pending || this.state.denied) return;
    this.saveIntent = undefined;
    this.update({
      draft: { ...this.state.draft, ...fields },
      dirty: true,
      preview: null,
    });
  }
  setFiles(files: ProfileFile[]) {
    if (this.state.pending || this.state.denied) return;
    this.saveIntent = undefined;
    this.update({ files: [...files], dirty: true, preview: null });
  }
  view(version: ProfileVersion) {
    if (this.state.pending || this.state.denied) return;
    this.adoptIntent = undefined;
    this.update({ viewing: version, preview: null });
  }
  async moreVersions() {
    const cursor = this.state.versionsCursor,
      pid = this.state.profile?.id;
    if (!cursor || !pid) return;
    await this.run(async (signal, current) => {
      const page = await this.api.versions(this.wid, pid, cursor, signal);
      if (current())
        this.update({
          versions: [...this.state.versions, ...page.items],
          versionsCursor: page.nextCursor,
        });
    });
  }
  // Explicit conflict reconciliation advances only the base, never the local fields/files.
  async rebase() {
    const pid = this.state.profile?.id;
    if (!pid) return;
    await this.run(async (signal, current) => {
      const p = await this.api.profile(this.wid, pid, signal);
      if (current()) {
        this.saveIntent = undefined;
        this.update({
          profile: p,
          preview: null,
          notice: "已读取当前修订，本地修改仍保留。请核对后保存。",
        });
      }
    });
  }
  async save() {
    if (this.state.pending || this.state.denied) return;
    if (!this.state.draft.name.trim()) {
      this.update({ error: "名称必填。" });
      return;
    }
    const data = { ...this.state.draft, name: this.state.draft.name.trim() };
    for (const k of Object.keys(data) as (keyof ProfileData)[]) {
      if (data[k] === "" || data[k] === undefined) delete data[k];
    }
    const input: VersionInput = {
      expectedRevision: this.state.profile?.revision ?? "0",
      data,
      files: [...this.state.files],
    };
    const fingerprint = JSON.stringify([this.state.profile?.id ?? "", input]);
    if (!this.saveIntent || this.saveIntent.fingerprint !== fingerprint)
      this.saveIntent = {
        fingerprint,
        input,
        createKey: crypto.randomUUID(),
        versionKey: crypto.randomUUID(),
      };
    const intent = this.saveIntent;
    await this.run(async (signal, current) => {
      if (!this.state.profile && !this.creation)
        this.creation = { name: data.name, key: intent.createKey };
      const profile =
        this.state.profile ??
        intent.created ??
        (await this.api.create(
          this.wid,
          this.kind,
          this.creation!.name,
          this.creation!.key,
          signal,
        ));
      if (!current()) return;
      intent.created = profile;
      intent.fingerprint = JSON.stringify([profile.id, intent.input]);
      this.update({ profile });
      const v = await this.api.save(
        this.wid,
        profile.id,
        intent.input,
        intent.versionKey,
        signal,
      );
      if (!current()) return;
      const updated = {
        ...profile,
        name: data.name,
        revision: v.revision,
        currentVersion: v,
      };
      this.saveIntent = undefined;
      this.creation = undefined;
      this.adoptIntent = undefined;
      this.update({
        profile: updated,
        draft: data,
        files: v.files,
        dirty: false,
        viewing: v,
        versions: [v, ...this.state.versions.filter((old) => old.id !== v.id)],
        items: [
          updated,
          ...this.state.items.filter((p) => p.id !== updated.id),
        ],
        preview: null,
        notice: "已保存新版本；项目继续保留原快照。",
      });
    });
  }
  async selectProject(id: string) {
    if (this.state.pending || this.state.denied) return;
    this.adoptIntent = undefined;
    this.update({
      project: null,
      history: [],
      historyCursor: null,
      preview: null,
    });
    if (!id) return;
    await this.run(async (signal, current) => {
      const [project, page] = await Promise.all([
        this.api.project(this.wid, id, signal),
        this.api.history(this.wid, id, "", signal),
      ]);
      if (current())
        this.update({
          project,
          history: page.items,
          historyCursor: page.nextCursor,
        });
    }, true);
  }
  async moreHistory() {
    const cursor = this.state.historyCursor,
      project = this.state.project?.id;
    if (!cursor || !project) return;
    await this.run(async (signal, current) => {
      const page = await this.api.history(this.wid, project, cursor, signal);
      if (current())
        this.update({
          history: [...this.state.history, ...page.items],
          historyCursor: page.nextCursor,
        });
    }, true);
  }
  async compare() {
    const project = this.state.project,
      p = this.state.profile,
      v = this.state.viewing;
    if (!project || !p || !v || this.state.dirty) return;
    await this.run(async (signal, current) => {
      this.update({preview:null});
      const preview = await this.api.compare(
        this.wid,
        project.id,
        p.id,
        v.id,
        signal,
      );
      if (current()) {
        this.adoptIntent = undefined;
        this.update({ preview });
      }
    }, true);
  }
  async adopt(confirmed: boolean) {
    const preview = this.state.preview,
      project = this.state.project,
      p = this.state.profile;
    if (
      !confirmed ||
      !preview ||
      !project ||
      !p ||
      this.state.dirty ||
      this.state.pending
    )
      return;
    const input: AdoptionInput = {
      projectRef: project.id,
      profileId: p.id,
      profileVersionId: preview.target.id,
      expectedProjectRevision: preview.projectRevision,
      previousSnapshotId: preview.previousSnapshotId,
      confirmChanges: true,
    };
    const fingerprint = JSON.stringify(input);
    if (!this.adoptIntent || this.adoptIntent.fingerprint !== fingerprint)
      this.adoptIntent = { fingerprint, key: crypto.randomUUID(), input };
    const intent = this.adoptIntent;
    await this.run(async (signal, current) => {
      await this.api.adopt(this.wid, intent.input, intent.key, signal);
      const [updated, page] = await Promise.all([
        this.api.project(this.wid, project.id, signal),
        this.api.history(this.wid, project.id, "", signal),
      ]);
      if (current()) {
        this.adoptIntent = undefined;
        this.update({
          project: updated,
          history: page.items,
          historyCursor: page.nextCursor,
          preview: null,
          notice: "已创建新的项目快照。",
        });
      }
    }, true);
  }
  deny(message = "身份或空间权限已变化，请重新加载页面。") {
    this.clear();
    this.update({ denied: true, error: message });
  }
  clear() {
    this.dispose();
    this.saveIntent = undefined;
    this.creation = undefined;
    this.adoptIntent = undefined;
    this.state = { ...initial(), denied: true };
    this.update({});
  }
  dispose() {
    this.request?.abort();
    this.generation++;
    this.mutating = false;
  }
}
