import { AuthError } from "./auth.ts";
import {
  characterAPI,
  type Character,
  type CharacterInput,
  type LicenseInput,
} from "./characters.ts";
type API = typeof characterAPI;
export type CharacterDraft = {
  name: string;
  imageFileVersionId: string;
  voiceFileVersionId: string | null;
};
export type LicenseDraft = {
  subjectType: "character" | "voice";
  rightsBasis: "self_owned" | "synthetic";
  region: string;
  startsAt: string;
  expiresAt: string;
  evidenceRef: string;
};
type State = {
  items: Character[];
  nextCursor: string | null;
  character: Character | null;
  pending: boolean;
  error: string;
  notice: string;
  denied: boolean;
};
const initial = (): State => ({
  items: [],
  nextCursor: null,
  character: null,
  pending: false,
  error: "",
  notice: "",
  denied: false,
});
function message(error: unknown) {
  if (!(error instanceof AuthError))
    return error instanceof Error ? error.message : "操作失败，请重试。";
  switch (error.code) {
    case "INVALID_INPUT":
      return "请检查填写内容：名称必填，许可须填写地域（两位大写字母）、起止时间（结束晚于开始）和证据引用。";
    case "CONFLICT":
      return "角色已被他人更新，或所选图片/音频不是当前空间的就绪版本。填写内容已保留，请刷新后核对。";
    case "NOT_FOUND":
      return "角色或许可不存在或已不可访问。填写内容已保留，请刷新列表后核对。";
    case "ASSET_VALIDATION_UNAVAILABLE":
      return "资产服务未配置或暂不可用。";
  }
  return error.message;
}
export class CharactersStore {
  private state = initial();
  private listeners = new Set<() => void>();
  private api: API;
  private generation = 0;
  private request?: AbortController;
  private query = "";
  private mutating = false;
  private intents = new Map<string, string>();
  private wid: string;
  constructor(wid: string, api: Partial<API> = {}) {
    this.wid = wid;
    this.api = { ...characterAPI, ...api };
  }
  snapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  dispose() {
    this.request?.abort();
  }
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
  private deny(error: unknown) {
    this.intents.clear();
    this.state = { ...initial(), denied: true };
    this.update({ error: message(error) });
  }
  // One idempotency key per distinct intent, so a retried request cannot create a second record.
  private key(operation: string, payload: unknown) {
    const fingerprint = `${operation}:${JSON.stringify(payload)}`;
    let key = this.intents.get(fingerprint);
    if (!key) {
      key = crypto.randomUUID();
      this.intents.set(fingerprint, key);
    }
    return { fingerprint, key };
  }
  private async run(
    action: (signal: AbortSignal, current: () => boolean) => Promise<void>,
  ): Promise<boolean> {
    if (this.state.pending || this.state.denied) return false;
    this.mutating = true;
    const { generation, signal } = this.begin();
    const current = () => generation === this.generation;
    try {
      await action(signal, current);
      return current();
    } catch (error) {
      if (!current()) return false;
      if (
        error instanceof AuthError &&
        ["UNAUTHENTICATED", "FORBIDDEN"].includes(error.code)
      )
        this.deny(error);
      else this.update({ error: message(error) });
      return false;
    } finally {
      if (current()) {
        this.mutating = false;
        this.update({ pending: false });
      }
    }
  }
  async load(query = this.query) {
    this.query = query;
    if (this.mutating || this.state.denied) return;
    const { generation, signal } = this.begin();
    try {
      const page = await this.api.list(this.wid, query, "", signal);
      if (generation === this.generation)
        this.update({ items: page.items, nextCursor: page.nextCursor });
    } catch (error) {
      if (generation !== this.generation) return;
      if (
        error instanceof AuthError &&
        ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
      )
        this.deny(error);
      else this.update({ error: message(error) });
    } finally {
      if (generation === this.generation) this.update({ pending: false });
    }
  }
  async loadMore() {
    const cursor = this.state.nextCursor;
    if (!cursor) return;
    await this.run(async (signal, current) => {
      const page = await this.api.list(this.wid, this.query, cursor, signal);
      if (current())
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
  private replace(character: Character) {
    this.update({
      character,
      items: [
        character,
        ...this.state.items.filter((i) => i.id !== character.id),
      ],
    });
  }
  async select(id: string) {
    await this.run(async (signal, current) => {
      const character = await this.api.get(this.wid, id, signal);
      if (current()) this.update({ character });
    });
  }
  async save(draft: CharacterDraft): Promise<boolean> {
    const base = this.state.character;
    const input: CharacterInput = {
      name: draft.name.trim(),
      imageFileVersionId: draft.imageFileVersionId,
      voiceFileVersionId: draft.voiceFileVersionId,
      ...(base ? { expectedRevision: base.revision } : {}),
    };
    const intent = this.key(base ? `update:${base.id}` : "create", input);
    return this.run(async (signal, current) => {
      const saved = base
        ? await this.api.update(this.wid, base.id, input, intent.key, signal)
        : await this.api.create(this.wid, input, intent.key, signal);
      this.intents.delete(intent.fingerprint);
      // 保存响应不含随时间变化的许可状态，需重新读取。
      const refreshed = await this.api.get(this.wid, saved.id, signal);
      if (current()) {
        this.replace(refreshed);
        this.update({
          notice: base ? `已保存为版本 ${saved.revision}。` : "已创建角色。",
        });
      }
    });
  }
  startNew() {
    if (!this.state.pending) this.update({ character: null, notice: "", error: "" });
  }
  async license(draft: LicenseDraft): Promise<boolean> {
    const character = this.state.character;
    if (!character) return false;
    const starts = new Date(draft.startsAt);
    const expires = new Date(draft.expiresAt);
    if (Number.isNaN(starts.getTime()) || Number.isNaN(expires.getTime())) {
      this.update({ error: "请填写有效的起止时间。" });
      return false;
    }
    const input: LicenseInput = {
      subjectType: draft.subjectType,
      subjectId: character.id,
      rightsBasis: draft.rightsBasis,
      purpose: "marketing",
      scope: "workspace",
      region: draft.region.trim(),
      startsAt: starts.toISOString().replace(/\.\d{3}Z$/, "Z"),
      expiresAt: expires.toISOString().replace(/\.\d{3}Z$/, "Z"),
      evidenceRef: draft.evidenceRef.trim(),
    };
    const intent = this.key("license", input);
    return this.run(async (signal, current) => {
      await this.api.license(this.wid, input, intent.key, signal);
      this.intents.delete(intent.fingerprint);
      const refreshed = await this.api.get(this.wid, character.id, signal);
      if (current()) {
        this.replace(refreshed);
        this.update({ notice: "已登记许可。" });
      }
    });
  }
  async revoke(licenseId: string): Promise<boolean> {
    const character = this.state.character;
    if (!character) return false;
    return this.run(async (signal, current) => {
      await this.api.revoke(this.wid, licenseId, signal);
      const refreshed = await this.api.get(this.wid, character.id, signal);
      if (current()) {
        this.replace(refreshed);
        this.update({
          notice: "许可已撤销，使用该角色的新提交和重试将被阻止。",
        });
      }
    });
  }
}
