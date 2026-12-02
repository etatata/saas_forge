import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import { test } from "node:test"
import { loadMessages } from "../i18n/request.ts"

const requiredKeys = [
  "settingsPage.title",
  "settingsPage.description",
  "settingsPage.switchWorkspace",
  "settingsPage.selectWorkspace",
  "settingsPage.selectWorkspacePlaceholder",
  "settingsPage.roles.owner",
  "settingsPage.roles.admin",
  "settingsPage.roles.member",
  "settingsPage.addWorkspace",
  "settingsPage.loading",
  "settingsPage.authRequired",
  "settingsPage.goToLogin",
  "settingsPage.reload",
  "settingsPage.listLabel",
  "settingsPage.list.workspace",
  "settingsPage.list.members",
  "settingsPage.list.role",
  "settingsPage.list.actions",
  "settingsPage.list.current",
  "settingsPage.list.switch",
  "settingsPage.list.loadMore",
  "settingsPage.details.title",
  "settingsPage.details.description",
  "settingsPage.details.name",
  "settingsPage.details.nameHelp",
  "settingsPage.details.saveName",
  "settingsPage.details.refresh",
  "settingsPage.create.title",
  "settingsPage.create.description",
  "settingsPage.create.name",
  "settingsPage.create.nameHelp",
  "settingsPage.create.submitting",
  "settingsPage.create.submit",
  "settingsPage.create.cancel",
  "settingsPage.switchDialog.title",
  "settingsPage.switchDialog.description",
  "settingsPage.switchDialog.save",
  "settingsPage.switchDialog.discard",
  "settingsPage.switchDialog.cancel",
  "errors.connection",
  "errors.unauthenticated",
  "errors.notFound",
  "errors.forbidden",
  "errors.conflict",
  "errors.invalidName",
  "notices.nameSaved",
  "notices.refreshed",
  "notices.refreshedWithDraft",
  "notices.created",
  "notices.createdWithDraft",
  "files.title",
  "restriction.description",
  "memberFee.title",
  "expiresAt",
]

function valueAt(messages: Record<string, unknown>, path: string) {
  return path.split(".").reduce<unknown>((value, segment) => {
    if (!value || typeof value !== "object") return undefined
    return (value as Record<string, unknown>)[segment]
  }, messages)
}

test("workspace settings message keys and ICU placeholders match", async () => {
  const zh = await loadMessages("zh-CN") as Record<string, unknown>
  const en = await loadMessages("en-US") as Record<string, unknown>
  for (const key of requiredKeys) {
    const zhValue = valueAt(zh.workspace as Record<string, unknown>, key)
    const enValue = valueAt(en.workspace as Record<string, unknown>, key)
    assert.equal(typeof zhValue, "string", `zh-CN missing workspace.${key}`)
    assert.equal(typeof enValue, "string", `en-US missing workspace.${key}`)
    const placeholders = (value: string) => [...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(match => match[1]).sort()
    assert.deepEqual(placeholders(zhValue as string), placeholders(enValue as string), key)
  }
})

test("workspace settings components do not embed locale-specific Chinese UI copy", () => {
  for (const path of [
    "components/workspaces/workspace-settings.tsx",
    "components/workspaces/workspace-files.tsx",
    "components/workspaces/restriction-notice.tsx",
    "components/workspaces/member-fee-settings.tsx",
  ]) {
    const source = readFileSync(resolve(process.cwd(), path), "utf8")
    assert.doesNotMatch(source, /[\u4e00-\u9fff]/u, path)
  }
})

test("workspace pages translate Store message descriptors at the UI boundary", () => {
  const settings = readFileSync(resolve(process.cwd(), "components/workspaces/workspace-settings.tsx"), "utf8")
  const team = readFileSync(resolve(process.cwd(), "components/workspaces/team-settings.tsx"), "utf8")
  assert.match(settings, /messageText\(state\.error\)/u)
  assert.match(settings, /messageText\(state\.notice\)/u)
  assert.match(team, /messageText\(state\.error\)/u)
  assert.match(team, /messageText\(state\.notice\)/u)
})

test("workspace file operations use the shared locale catalog", () => {
  const source = readFileSync(resolve(process.cwd(), "components/workspaces/workspace-files.tsx"), "utf8")
  assert.match(source, /useTranslations\("workspace\.files"\)/u)
  for (const key of ["title", "select", "upload", "cancel", "refresh", "empty", "preview", "play", "download", "remove", "confirm", "close", "missing", "maintenance", "failure", "integrity", "ready", "load"]) {
    assert.match(source, new RegExp(`t\\("${key}"\\)`), key)
  }
})

test("restricted workspace and fee limit states use the shared locale catalog", () => {
  const restriction = readFileSync(resolve(process.cwd(), "components/workspaces/restriction-notice.tsx"), "utf8")
  const memberFee = readFileSync(resolve(process.cwd(), "components/workspaces/member-fee-settings.tsx"), "utf8")
  assert.match(restriction, /useTranslations\("workspace\.restriction"\)/u)
  assert.match(memberFee, /useTranslations\("workspace\.memberFee"\)/u)
  for (const key of ["title", "loadFailed", "reauthenticationRequired", "conflict", "saveFailed", "resultPending", "hint", "single", "monthly", "reason", "retryOperation", "save", "loading", "reload", "close"]) {
    assert.match(memberFee, new RegExp(`t\\("${key}"`), key)
  }
})

test("team invitation dates use the active locale formatter", () => {
  const source = readFileSync(resolve(process.cwd(), "components/workspaces/team-settings.tsx"), "utf8")
  assert.match(source, /useFormatter\(\)/u)
  assert.match(source, /format\.dateTime\(new Date\(invitation\.expiresAt\)/u)
  assert.doesNotMatch(source, /toLocaleString\(\)/u)
})
