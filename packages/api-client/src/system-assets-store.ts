import { AuthError } from "./auth.ts";
import { profileAPI, type ProfileProject } from "./profiles.ts";
import {
  systemAssetAPI,
  type ProjectSystemAsset,
  type SystemAsset,
  type SystemAssetKind,
} from "./system-assets.ts";
type API = typeof systemAssetAPI & { projects: typeof profileAPI.projects };
export type SystemAssetFilter = { kind: SystemAssetKind | ""; q: string };
type State = {
  open: boolean | null;
  items: SystemAsset[];
  nextCursor: string | null;
  projects: ProfileProject[];
  projectId: string;
  references: ProjectSystemAsset[];
  pending: boolean;
  error: string;
  notice: string;
  denied: boolean;
};
const initial = (): State => ({
  open: null,
  items: [],
  nextCursor: null,
  projects: [],
  projectId: "",
  references: [],
  pending: false,
  error: "",
  notice: "",
  denied: false,
});
const maxProjectPages = 5;
// The asset list and the project/reference requests run independently, so loading
// projects on mount does not cancel the list.
type Lane = "list" | "project";
function message(error: unknown) {
  if (!(error instanceof AuthError))
    return error instanceof Error ? error.message : "操作失败，请重试。";
  switch (error.code) {
    case "NOT_FOUND":
      return "资料或项目不存在或已不可访问，请刷新后重试。";
    case "INVALID_INPUT":
      return "筛选条件无效，请缩短搜索词后重试。";
    case "ASSET_VALIDATION_UNAVAILABLE":
      return "资产服务未配置或暂不可用。";
  }
  return error.message;
}
export class SystemAssetsStore {
  private state = initial();
  private listeners = new Set<() => void>();
  private api: API;
  private lanes: Record<Lane, { generation: number; request?: AbortController }> = {
    list: { generation: 0 },
    project: { generation: 0 },
  };
  private inflight = 0;
  private filter: SystemAssetFilter = { kind: "", q: "" };
  private wid: string;
  constructor(wid: string, api: Partial<API> = {}) {
    this.wid = wid;
    this.api = { ...systemAssetAPI, projects: profileAPI.projects, ...api };
  }
  snapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  dispose() {
    this.lanes.list.request?.abort();
    this.lanes.project.request?.abort();
  }
  private update(patch: Partial<State>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((f) => f());
  }
  private close() {
    this.update({ open: false, items: [], nextCursor: null });
  }
  private async run(
    lane: Lane,
    action: (signal: AbortSignal, current: () => boolean) => Promise<void>,
  ): Promise<boolean> {
    if (this.state.denied) return false;
    const slot = this.lanes[lane];
    slot.request?.abort();
    const request = (slot.request = new AbortController());
    const generation = ++slot.generation;
    const current = () =>
      generation === slot.generation && !this.state.denied;
    this.inflight++;
    this.update({ pending: true, error: "", notice: "" });
    try {
      await action(request.signal, current);
      return current();
    } catch (error) {
      if (!current()) return false;
      if (
        error instanceof AuthError &&
        ["UNAUTHENTICATED", "FORBIDDEN"].includes(error.code)
      )
        this.update({ ...initial(), denied: true, error: message(error) });
      else {
        if (error instanceof AuthError && error.code === "SYSTEM_ASSETS_CLOSED")
          this.close();
        this.update({ error: message(error) });
      }
      return false;
    } finally {
      this.inflight--;
      this.update({ pending: this.inflight > 0 });
    }
  }
  async load(filter: SystemAssetFilter = this.filter) {
    this.filter = { kind: filter.kind, q: filter.q.trim() };
    await this.run("list", async (signal, current) => {
      const page = await this.api.list(
        this.wid,
        { ...this.filter, cursor: "" },
        signal,
      );
      if (!current()) return;
      if (!page.open) this.close();
      else
        this.update({
          open: true,
          items: page.items,
          nextCursor: page.nextCursor,
        });
    });
  }
  async loadMore() {
    const cursor = this.state.nextCursor;
    if (!cursor || this.state.pending) return;
    await this.run("list", async (signal, current) => {
      const page = await this.api.list(
        this.wid,
        { ...this.filter, cursor },
        signal,
      );
      if (!current()) return;
      if (!page.open) return this.close();
      this.update({
        items: [
          ...this.state.items,
          ...page.items.filter(
            (i) => !this.state.items.some((o) => o.id === i.id),
          ),
        ],
        nextCursor: page.nextCursor,
      });
    });
  }
  async loadProjects() {
    await this.run("project", async (signal, current) => {
      const projects: ProfileProject[] = [];
      let cursor = "";
      for (let page = 0; page < maxProjectPages; page++) {
        const result = await this.api.projects(this.wid, cursor, signal);
        projects.push(...result.items);
        if (!result.nextCursor) break;
        cursor = result.nextCursor;
      }
      if (!current()) return;
      const projectId = projects.some((p) => p.id === this.state.projectId)
        ? this.state.projectId
        : (projects[0]?.id ?? "");
      this.update({ projects, projectId, references: [] });
      if (projectId) await this.refreshReferences(projectId, signal, current);
    });
  }
  async chooseProject(projectId: string) {
    this.update({ projectId, references: [] });
    if (!projectId) return;
    await this.run("project", (signal, current) =>
      this.refreshReferences(projectId, signal, current),
    );
  }
  private async refreshReferences(
    projectId: string,
    signal: AbortSignal,
    current: () => boolean,
  ) {
    const result = await this.api.references(this.wid, projectId, signal);
    if (current() && this.state.projectId === projectId)
      this.update({ references: result.items });
  }
  async select(assetId: string): Promise<boolean> {
    if (this.state.denied || this.state.pending) return false;
    if (this.state.open === false) {
      this.update({ error: "系统资料暂未开放。", notice: "" });
      return false;
    }
    const project = this.state.projects.find(
      (p) => p.id === this.state.projectId,
    );
    if (!project) {
      this.update({ error: "请先选择项目。", notice: "" });
      return false;
    }
    let archived = false;
    const ok = await this.run("project", async (signal, current) => {
      try {
        const { created } = await this.api.select(
          this.wid,
          assetId,
          { projectId: project.id, purpose: "marketing" },
          signal,
        );
        await this.refreshReferences(project.id, signal, current);
        if (current())
          this.update({
            notice: created
              ? `已选入「${project.name}」。`
              : `该资料已在「${project.name}」中，未重复添加。`,
          });
      } catch (error) {
        archived =
          error instanceof AuthError && error.code === "SYSTEM_ASSET_ARCHIVED";
        throw error;
      }
    });
    if (archived) {
      const error = this.state.error;
      await Promise.all([
        this.run("list", async (signal, current) => {
          const page = await this.api.list(
            this.wid,
            { ...this.filter, cursor: "" },
            signal,
          );
          if (current() && page.open)
            this.update({ items: page.items, nextCursor: page.nextCursor });
        }),
        this.run("project", (signal, current) =>
          this.refreshReferences(project.id, signal, current),
        ),
      ]);
      this.update({ error });
    }
    return ok;
  }
}
