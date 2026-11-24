"use client"

import { ProjectQuoteReview } from "../creative/project-quote-review"

import { MerchantSidebar } from "@/components/merchant-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore } from "react"
import {
  Building2,
  ImagePlus,
  LoaderCircle,
  Plus,
  Search,
  Shapes,
  ShoppingBag,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ProfilesStore } from "../../../../packages/api-client/src/profiles-store"
import {
  profileAPI,
  readProfileImage,
  type AssetProfile,
  type ProfileData,
  type ProfileFile,
  type ProfileKind,
  type ProfileVersion,
  type ProfileSnapshot,
  type ProfileProject,
} from "../../../../packages/api-client/src/profiles"
import {
  listMaterialAssets,
  readMaterialPreview,
  type MaterialUpload,
} from "../../../../packages/api-client/src/materials"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { onSessionChange } from "../../../../packages/api-client/src/session-events"

const kinds = [
  { kind: "product", path: "products", label: "商品", icon: ShoppingBag },
  { kind: "store", path: "stores", label: "门店", icon: Building2 },
  { kind: "brand", path: "brands", label: "品牌", icon: Shapes },
] as const
const fieldLabels: Record<string, string> = {
  name: "名称",
  price: "售价",
  currency: "币种",
  sellingPoints: "卖点",
  salesStatus: "销售状态",
  promotionEndsAt: "活动截止时间",
  description: "介绍",
  address: "地址",
  openingHours: "营业时间",
  features: "门店特色",
  brandId: "所属品牌",
  storeIds: "关联门店",
  brandColor: "品牌色",
}
const roleLabels: Record<ProfileFile["role"], string> = {
  image: "商品图片",
  photo: "门店照片",
  logo: "品牌标志",
  light_logo: "浅色版标志",
  dark_logo: "深色版标志",
}
function text(value: unknown): string {
  if (value === undefined || value === null || value === "") return "未填写"
  if (Array.isArray(value)) return value.map(text).join("、")
  return typeof value === "object" ? JSON.stringify(value) : String(value)
}
function promotionTimeInput(value?: string) {
  if (!value) return ""
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ""
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
const confirmationLabels: Record<string, string> = {
  storyboard: "分镜",
  licenses: "授权检查",
  quote: "报价",
}
function confirmations(items: string[]) {
  return items.map((i) => confirmationLabels[i] ?? i).join("、")
}
function ImagePreview({
  workspaceId,
  profileId,
  versionId,
  file,
  upload,
}: {
  workspaceId: string
  profileId?: string
  versionId?: string
  file?: ProfileFile
  upload?: MaterialUpload
}) {
  const fileId = file?.fileVersionId,
    uploadId = upload?.id,
    uploadVersion = upload?.versionId
  const [url, setUrl] = useState("")
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    let active = true,
      objectUrl = ""
    const promise = uploadId
      ? readMaterialPreview(
          workspaceId,
          { id: uploadId, versionId: uploadVersion! },
          request.signal
        )
      : readProfileImage(
          workspaceId,
          profileId!,
          versionId!,
          fileId!,
          request.signal
        )
    void promise
      .then((blob) => {
        if (active) {
          objectUrl = URL.createObjectURL(blob)
          setUrl(objectUrl)
        }
      })
      .catch(() => {
        if (active) setFailed(true)
      })
    return () => {
      active = false
      request.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [workspaceId, profileId, versionId, fileId, uploadId, uploadVersion])
  if (failed)
    return (
      <span
        role="status"
        className="grid min-h-24 place-items-center bg-muted p-3 text-xs"
      >
        图片暂不可预览
      </span>
    )
  if (!url)
    return (
      <span className="grid min-h-24 place-items-center bg-muted">
        <ImagePlus className="size-7 text-muted-foreground" />
      </span>
    )
  return (
    <img
      src={url}
      alt={upload?.name ?? roleLabels[file!.role]}
      className="h-40 w-full rounded-xl bg-muted object-contain"
    />
  )
}
function FrozenVersion({
  workspaceId,
  profileId,
  version,
}: {
  workspaceId: string
  profileId: string
  version: ProfileVersion | ProfileSnapshot
}) {
  const vid =
    "profileVersionId" in version ? version.profileVersionId : version.id
  return (
    <div className="space-y-4">
      <dl className="grid gap-3 sm:grid-cols-2">
        {Object.entries(version.data).map(([key, value]) => (
          <div key={key} className="rounded-lg border p-3">
            <dt className="text-xs text-muted-foreground">
              {fieldLabels[key] ?? key}
            </dt>
            <dd className="mt-1 text-sm break-words whitespace-pre-wrap">
              {text(value)}
            </dd>
          </div>
        ))}
      </dl>
      <div className="grid gap-3 sm:grid-cols-2">
        {version.files.map((file, index) => (
          <figure
            key={`${file.fileVersionId}-${file.role}`}
            className="overflow-hidden rounded-xl border p-2"
          >
            <ImagePreview
              key={file.fileVersionId}
              workspaceId={workspaceId}
              profileId={profileId}
              versionId={vid}
              file={file}
            />
            <figcaption className="mt-2 text-xs break-all text-muted-foreground">
              {roleLabels[file.role]} · 文件 {index + 1}
              <br />
              {file.fileVersionId}
            </figcaption>
          </figure>
        ))}
      </div>
    </div>
  )
}

export function ProfileLibrary({
  workspaceId,
  kind,
}: {
  workspaceId: string
  kind: ProfileKind
}) {
  const [store] = useState(() => new ProfilesStore(workspaceId, kind))
  const data = useSyncExternalStore(
    store.subscribe,
    store.snapshot,
    store.snapshot
  )
  const [query, setQuery] = useState("")
  const [editing, setEditing] = useState(false)
  const [consent, setConsent] = useState(false)
  const [images, setImages] = useState<MaterialUpload[]>([])
  const [imagesCursor, setImagesCursor] = useState<string | null>(null)
  const [projects, setProjects] = useState<ProfileProject[]>([])
  const [projectsCursor, setProjectsCursor] = useState<string | null>(null)
  const [brands, setBrands] = useState<AssetProfile[]>([])
  const [stores, setStores] = useState<AssetProfile[]>([])
  const [brandCursor, setBrandCursor] = useState<string | null>(null)
  const [storeCursor, setStoreCursor] = useState<string | null>(null)
  const [auxError, setAuxError] = useState("")
  const [auxBusy, setAuxBusy] = useState(false)
  const [projectName, setProjectName] = useState("")
  const [historical, setHistorical] = useState<ProfileSnapshot | null>(null)
  const projectIntent = useRef<{ name: string; key: string } | null>(null)
  const auxRequest = useRef<AbortController | null>(null)
  const option = kinds.find((item) => item.kind === kind)!
  useEffect(() => {
    void store.load(query)
  }, [store, query])
  useEffect(() => {
    const request = new AbortController()
    auxRequest.current = request
    let active = true
    void Promise.allSettled([
      listMaterialAssets(
        workspaceId,
        { kind: "image", state: "ready" },
        request.signal
      ),
      profileAPI.projects(workspaceId, "", request.signal),
      profileAPI.list(workspaceId, "brand", "", "", request.signal),
      profileAPI.list(workspaceId, "store", "", "", request.signal),
    ]).then((results) => {
      if (!active) return
      const denied = results.find(
        (r) =>
          r.status === "rejected" &&
          r.reason instanceof AuthError &&
          ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(r.reason.code)
      )
      if (denied) {
        store.deny()
        return
      }
      const [i, p, b, s] = results
      if (i.status === "fulfilled") {
        setImages(i.value.items)
        setImagesCursor(i.value.nextCursor)
      }
      if (p.status === "fulfilled") {
        setProjects(p.value.items)
        setProjectsCursor(p.value.nextCursor)
      }
      if (b.status === "fulfilled") {
        setBrands(b.value.items)
        setBrandCursor(b.value.nextCursor)
      }
      if (s.status === "fulfilled") {
        setStores(s.value.items)
        setStoreCursor(s.value.nextCursor)
      }
      if (results.some((r) => r.status === "rejected"))
        setAuxError("部分图片、项目或关联资料加载失败，请重新加载页面。")
    })
    const unsubscribe = store.subscribe(() => {
      if (store.snapshot().denied) {
        active = false
        request.abort()
        setImages([])
        setProjects([])
        setBrands([])
        setStores([])
        setHistorical(null)
        setEditing(false)
        setConsent(false)
        projectIntent.current = null
      }
    })
    const stop = onSessionChange("merchant", () => {
      active = false
      request.abort()
      store.deny()
      setImages([])
      setProjects([])
      setBrands([])
      setStores([])
      setHistorical(null)
      setAuxError("登录身份已变化，请重新加载页面。")
    })
    return () => {
      active = false
      request.abort()
      stop()
      unsubscribe()
      store.dispose()
    }
  }, [workspaceId, store])
  async function moreOptions(type: "image" | "project" | "brand" | "store") {
    if (auxBusy || !auxRequest.current) return
    setAuxBusy(true)
    setAuxError("")
    const signal = auxRequest.current.signal
    try {
      if (type === "image" && imagesCursor) {
        const p = await listMaterialAssets(
          workspaceId,
          { kind: "image", state: "ready", cursor: imagesCursor },
          signal
        )
        if (!signal.aborted) {
          setImages((old) => [...old, ...p.items])
          setImagesCursor(p.nextCursor)
        }
      }
      if (type === "project" && projectsCursor) {
        const p = await profileAPI.projects(workspaceId, projectsCursor, signal)
        if (!signal.aborted) {
          setProjects((old) => [...old, ...p.items])
          setProjectsCursor(p.nextCursor)
        }
      }
      if (type === "brand" && brandCursor) {
        const p = await profileAPI.list(
          workspaceId,
          "brand",
          "",
          brandCursor,
          signal
        )
        if (!signal.aborted) {
          setBrands((old) => [...old, ...p.items])
          setBrandCursor(p.nextCursor)
        }
      }
      if (type === "store" && storeCursor) {
        const p = await profileAPI.list(
          workspaceId,
          "store",
          "",
          storeCursor,
          signal
        )
        if (!signal.aborted) {
          setStores((old) => [...old, ...p.items])
          setStoreCursor(p.nextCursor)
        }
      }
    } catch (error) {
      if (!signal.aborted) {
        if (
          error instanceof AuthError &&
          ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
        )
          store.deny()
        else setAuxError("加载更多失败，请重试。")
      }
    } finally {
      if (!signal.aborted) setAuxBusy(false)
    }
  }
  async function createProject() {
    if (auxBusy || !auxRequest.current || !projectName.trim()) return
    if (projectIntent.current?.name !== projectName.trim())
      projectIntent.current = {
        name: projectName.trim(),
        key: crypto.randomUUID(),
      }
    setAuxBusy(true)
    setAuxError("")
    const signal = auxRequest.current.signal
    try {
      const p = await profileAPI.createProject(
        workspaceId,
        projectIntent.current.name,
        projectIntent.current.key,
        signal
      )
      if (signal.aborted) return
      setProjects((old) => [p, ...old.filter((item) => item.id !== p.id)])
      projectIntent.current = null
      setProjectName("")
      await store.selectProject(p.id)
    } catch (error) {
      if (!signal.aborted) {
        if (
          error instanceof AuthError &&
          ["UNAUTHENTICATED", "FORBIDDEN", "NOT_FOUND"].includes(error.code)
        )
          store.deny()
        else
          setAuxError(error instanceof Error ? error.message : "创建项目失败")
      }
    } finally {
      if (!signal.aborted) setAuxBusy(false)
    }
  }
  const safeToLeave = () =>
    !data.dirty || window.confirm("当前修改尚未保存，确定放弃这些修改吗？")
  const changeProfile = (p: AssetProfile) => {
    if (safeToLeave()) {
      setEditing(false)
      setConsent(false)
      setHistorical(null)
      void store.select(p)
    }
  }
  const change = (key: keyof ProfileData, value: string) =>
    store.edit({ [key]: value })
  const selectedSnapshot = data.project?.selections.find(
    (s) => s.profileId === data.profile?.id
  )
  const roleOptions: ProfileFile["role"][] =
    kind === "product"
      ? ["image"]
      : kind === "store"
        ? ["photo"]
        : ["logo", "light_logo", "dark_logo"]
  const fields: (keyof ProfileData)[] =
    kind === "product"
      ? ["name", "price", "sellingPoints", "salesStatus"]
      : kind === "store"
        ? ["name", "address", "openingHours", "features"]
        : ["name", "description", "brandColor"]
  const busy = data.pending || auxBusy
  if (data.denied)
    return (
      <main className="p-8">
        <p role="alert">
          {data.error || "身份或空间权限已变化，请重新加载页面。"}
        </p>
        <a href="/spaces" className="mt-4 inline-block underline">
          返回空间列表
        </a>
      </main>
    )
  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar workspaceId={workspaceId} section="assets" assetPage={option.path} beforeNavigate={safeToLeave} />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <header>
          <h1 className="text-3xl font-semibold">资产</h1>
          <p className="mt-2 text-sm text-muted-foreground">
            维护{option.label}资料；保存新版本后，项目仍保留实际采用的快照。
          </p>
        </header>
        <nav aria-label="资产分类" className="flex gap-6 border-b pb-3">
          <a
            href={`/w/${workspaceId}/assets/materials`}
            onClick={(e) => {
              if (!safeToLeave()) e.preventDefault()
            }}
          >
            素材
          </a>
          {kinds.map((item) => (
            <a
              key={item.kind}
              href={`/w/${workspaceId}/assets/${item.path}`}
              aria-current={kind === item.kind ? "page" : undefined}
              onClick={(e) => {
                if (!safeToLeave()) e.preventDefault()
              }}
              className={
                kind === item.kind
                  ? "font-semibold text-primary"
                  : "text-muted-foreground"
              }
            >
              {item.label}
            </a>
          ))}
          <a
            href={`/w/${workspaceId}/assets/characters`}
            onClick={(e) => {
              if (!safeToLeave()) e.preventDefault()
            }}
            className="text-muted-foreground"
          >
            角色
          </a>
          <a
            href={`/w/${workspaceId}/assets/system`}
            onClick={(e) => {
              if (!safeToLeave()) e.preventDefault()
            }}
            className="text-muted-foreground"
          >
            系统资料
          </a>
        </nav>
        <div className="flex flex-wrap gap-3">
          <label className="relative max-w-lg flex-1">
            <span className="sr-only">搜索{option.label}</span>
            <Search className="absolute top-2.5 left-3 size-4 text-muted-foreground" />
            <Input
              aria-label={`搜索${option.label}`}
              value={query}
              onValueChange={setQuery}
              disabled={editing || busy}
              placeholder={`搜索${option.label}`}
              className="pl-9"
            />
          </label>
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => void store.load()}
          >
            刷新列表
          </Button>
          <Button
            className="ml-auto"
            disabled={busy}
            onClick={() => {
              if (safeToLeave()) {
                store.newProfile()
                setEditing(true)
                setConsent(false)
                setHistorical(null)
              }
            }}
          >
            <Plus />
            新增{option.label}
          </Button>
        </div>
        {(data.error || auxError) && (
          <div
            role="alert"
            className="rounded-lg border border-destructive p-4 text-sm text-destructive"
          >
            {data.error || auxError}
            <a href="/spaces" className="ml-3 underline">
              返回空间列表
            </a>
          </div>
        )}
        {data.notice && (
          <p role="status" className="rounded-lg bg-primary/10 p-3 text-sm">
            {data.notice}
          </p>
        )}
        {data.pending && (
          <p role="status" className="flex items-center gap-2 text-sm">
            <LoaderCircle className="size-4 animate-spin" />
            正在处理…
          </p>
        )}
        <div className="grid items-start gap-5 lg:grid-cols-[300px_1fr]">
          <section
            aria-label={`${option.label}列表`}
            className="space-y-3 rounded-2xl border bg-card p-3"
          >
            {data.items.map((p) => (
              <button
                key={p.id}
                disabled={busy}
                onClick={() => changeProfile(p)}
                className={`flex w-full items-center gap-4 rounded-xl border p-3 text-left ${data.profile?.id === p.id ? "border-primary bg-primary/10" : "hover:bg-muted"}`}
              >
                <span className="w-20 shrink-0 overflow-hidden rounded-lg [&_img]:h-20">
                  {p.currentVersion?.files[0] ? (
                    <ImagePreview
                      key={`${p.currentVersion.id}-${p.currentVersion.files[0].fileVersionId}`}
                      workspaceId={workspaceId}
                      profileId={p.id}
                      versionId={p.currentVersion.id}
                      file={p.currentVersion.files[0]}
                    />
                  ) : (
                    <option.icon className="m-6 size-7 text-muted-foreground" />
                  )}
                </span>
                <span className="min-w-0">
                  <span className="block font-semibold break-words">
                    {p.name}
                  </span>
                  <span className="mt-2 block text-xs text-muted-foreground">
                    版本 {p.revision}
                    {p.currentVersion?.data.price
                      ? p.currentVersion.data.currency
                        ? ` · ${p.currentVersion.data.currency} ${p.currentVersion.data.price}`
                        : ` · 售价 ${p.currentVersion.data.price}（未标注币种）`
                      : ""}
                  </span>
                </span>
              </button>
            ))}
            {!data.items.length && !data.pending && (
              <p className="p-6 text-sm text-muted-foreground">
                {query ? "没有匹配的资料" : "还没有资料，请新增。"}
              </p>
            )}
            {data.nextCursor && (
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => void store.more()}
              >
                加载更多资料
              </Button>
            )}
          </section>
          <section className="min-w-0 space-y-6 rounded-2xl border bg-card p-5 lg:p-6">
            {!editing && !data.profile && (
              <p className="py-20 text-center text-muted-foreground">
                选择一项{option.label}查看资料，或新增资料。
              </p>
            )}
            {(editing || data.profile) && (
              <>
                <header className="flex flex-wrap items-center gap-3">
                  <h2 className="mr-auto text-2xl font-semibold">
                    {data.profile?.name ?? `新增${option.label}`}
                  </h2>
                  {!editing && (
                    <Button
                      variant="outline"
                      disabled={busy}
                      onClick={() => setEditing(true)}
                    >
                      编辑{option.label}
                    </Button>
                  )}
                </header>
                {editing ? (
                  <form
                    className="space-y-4"
                    onSubmit={(e) => {
                      e.preventDefault()
                      void store.save()
                    }}
                  >
                    <fieldset disabled={busy} className="space-y-4">
                      {fields.map((field) => (
                        <label key={field} className="block space-y-2 text-sm">
                          <span>
                            {fieldLabels[field]}
                            {field === "name" ? " *" : "（可选）"}
                          </span>
                          <Input
                            aria-label={fieldLabels[field]}
                            required={field === "name"}
                            value={String(data.draft[field] ?? "")}
                            maxLength={
                              field === "name"
                                ? 255
                                : field === "price"
                                  ? 128
                                  : field === "openingHours" ||
                                      field === "address"
                                    ? 2000
                                    : field === "brandColor" ||
                                        field === "salesStatus"
                                      ? 128
                                      : 8000
                            }
                            onValueChange={(value) => change(field, value)}
                            inputMode={
                              field === "price" ? "decimal" : undefined
                            }
                          />
                        </label>
                      ))}
                      {kind === "product" && (
                        <label className="block space-y-2 text-sm">
                          <span>活动截止时间（本地时间，可选）</span>
                          <Input
                            aria-label="活动截止时间"
                            type="datetime-local"
                            value={promotionTimeInput(data.draft.promotionEndsAt)}
                            onChange={(event) => {
                              const value = event.target.value
                              const date = new Date(value)
                              if (!value || Number.isFinite(date.getTime())) {
                                change("promotionEndsAt", value ? date.toISOString() : "")
                              }
                            }}
                          />
                        </label>
                      )}
                      {kind === "product" && (
                        <label className="block space-y-2 text-sm">
                          <span>售价币种（填写售价时必选）</span>
                          <select
                            aria-label="售价币种"
                            className="block rounded-lg border bg-background p-2"
                            value={data.draft.currency ?? ""}
                            onChange={(e) =>
                              store.edit({
                                currency: e.target.value as "CNY" | undefined,
                              })
                            }
                          >
                            <option value="">请选择</option>
                            <option value="CNY">CNY · 人民币</option>
                          </select>
                        </label>
                      )}
                      {kind !== "brand" && (
                        <label className="block space-y-2 text-sm">
                          <span>所属品牌（可选）</span>
                          <select
                            aria-label="所属品牌"
                            value={data.draft.brandId ?? ""}
                            onChange={(e) => change("brandId", e.target.value)}
                            className="block max-w-full rounded-lg border bg-background p-2"
                          >
                            <option value="">未关联</option>
                            {data.draft.brandId &&
                              !brands.some(
                                (p) => p.id === data.draft.brandId
                              ) && (
                                <option value={data.draft.brandId}>
                                  {data.draft.brandId}
                                </option>
                              )}
                            {brands.map((p) => (
                              <option key={p.id} value={p.id}>
                                {p.name}
                              </option>
                            ))}
                          </select>
                          {brandCursor && (
                            <Button
                              type="button"
                              variant="outline"
                              onClick={() => void moreOptions("brand")}
                            >
                              加载更多品牌
                            </Button>
                          )}
                        </label>
                      )}
                      {kind === "brand" && (
                        <div className="space-y-2 text-sm">
                          <p>关联门店（可选）</p>
                          {stores.map((p) => (
                            <label
                              key={p.id}
                              className="mr-4 inline-flex items-center gap-2"
                            >
                              <input
                                type="checkbox"
                                checked={
                                  data.draft.storeIds?.includes(p.id) ?? false
                                }
                                onChange={(e) =>
                                  store.edit({
                                    storeIds: e.target.checked
                                      ? [...(data.draft.storeIds ?? []), p.id]
                                      : (data.draft.storeIds ?? []).filter(
                                          (id) => id !== p.id
                                        ),
                                  })
                                }
                              />
                              {p.name}
                            </label>
                          ))}
                          {storeCursor && (
                            <Button
                              type="button"
                              variant="outline"
                              onClick={() => void moreOptions("store")}
                            >
                              加载更多门店
                            </Button>
                          )}
                        </div>
                      )}
                      <div className="space-y-3 border-t pt-4">
                        <h3 className="font-semibold">
                          {kind === "product"
                            ? "商品图片"
                            : kind === "store"
                              ? "门店照片"
                              : "品牌标志"}
                          （可选）
                        </h3>
                        <p className="text-xs text-muted-foreground">
                          从当前空间选择已就绪图片。每次保存固定精确文件版本；上传图片请前往素材页。
                        </p>
                        {data.files.map((file, index) => (
                          <div
                            key={`${file.fileVersionId}-${file.role}`}
                            className="flex flex-wrap items-center gap-2 rounded-lg border p-2"
                          >
                            <span className="mr-auto text-xs break-all">
                              {roleLabels[file.role]} ·{" "}
                              {images.find(
                                (i) => i.versionId === file.fileVersionId
                              )?.name ?? file.fileVersionId}
                            </span>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              onClick={() =>
                                store.setFiles(
                                  data.files.filter((_, i) => i !== index)
                                )
                              }
                            >
                              移除此引用
                            </Button>
                          </div>
                        ))}
                        <div className="grid gap-3 sm:grid-cols-2">
                          {images.map((image) => (
                            <div
                              key={image.versionId}
                              className="space-y-2 rounded-lg border p-2"
                            >
                              <ImagePreview
                                workspaceId={workspaceId}
                                upload={image}
                              />
                              <p className="truncate text-sm">{image.name}</p>
                              <div className="flex flex-wrap gap-2">
                                {roleOptions.map((role) => (
                                  <Button
                                    key={role}
                                    type="button"
                                    variant="outline"
                                    size="sm"
                                    disabled={
                                      data.files.length >= 20 ||
                                      data.files.some(
                                        (f) =>
                                          f.role === role &&
                                          f.fileVersionId === image.versionId
                                      )
                                    }
                                    onClick={() =>
                                      store.setFiles([
                                        ...data.files,
                                        {
                                          role,
                                          fileVersionId: image.versionId,
                                        },
                                      ])
                                    }
                                  >
                                    选为{roleLabels[role]}
                                  </Button>
                                ))}
                              </div>
                            </div>
                          ))}
                        </div>
                        {!images.length && (
                          <p className="text-sm text-muted-foreground">
                            没有可选图片，可先保存纯文字资料。
                          </p>
                        )}
                        {imagesCursor && (
                          <Button
                            type="button"
                            variant="outline"
                            onClick={() => void moreOptions("image")}
                          >
                            加载更多图片
                          </Button>
                        )}
                      </div>
                      <div className="flex flex-wrap gap-3">
                        <Button
                          type="submit"
                          disabled={!data.draft.name.trim()}
                        >
                          保存新版本
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          onClick={() => {
                            if (safeToLeave()) {
                              if (data.profile) void store.select(data.profile)
                              else store.newProfile()
                              setEditing(false)
                            }
                          }}
                        >
                          关闭编辑
                        </Button>
                        {data.error && data.profile && (
                          <Button
                            type="button"
                            variant="outline"
                            onClick={() => void store.rebase()}
                          >
                            读取当前修订并保留修改
                          </Button>
                        )}
                      </div>
                      <p className="text-xs text-muted-foreground">
                        保存失败保留输入。发生冲突时，先读取当前修订并核对，再保存本地修改。
                      </p>
                    </fieldset>
                  </form>
                ) : (
                  data.viewing && (
                    <FrozenVersion
                      key={data.viewing.id}
                      workspaceId={workspaceId}
                      profileId={data.profile!.id}
                      version={data.viewing}
                    />
                  )
                )}
                {data.profile && (
                  <section className="space-y-3 border-t pt-5">
                    <h3 className="font-semibold">版本历史</h3>
                    <div className="flex flex-wrap gap-2">
                      {data.versions.map((v) => (
                        <Button
                          key={v.id}
                          variant={
                            data.viewing?.id === v.id ? "default" : "outline"
                          }
                          disabled={busy || data.dirty}
                          onClick={() => {
                            store.view(v)
                            setConsent(false)
                            setEditing(false)
                          }}
                        >
                          版本 {v.revision}
                          {v.schemaVersion === 1 ? " · 历史格式" : ""}
                        </Button>
                      ))}
                    </div>
                    {data.versionsCursor && (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() => void store.moreVersions()}
                      >
                        加载更早版本
                      </Button>
                    )}
                  </section>
                )}
              </>
            )}
            <section className="space-y-4 border-t pt-5">
              <h3 className="font-semibold">项目引用快照</h3>
              <label className="block space-y-2 text-sm">
                <span>选择项目</span>
                <select
                  aria-label="选择项目"
                  value={data.project?.id ?? ""}
                  disabled={busy}
                  onChange={(e) => {
                    setConsent(false)
                    setHistorical(null)
                    void store.selectProject(e.target.value)
                  }}
                  className="block w-full rounded-lg border bg-background p-2"
                >
                  <option value="">请选择项目</option>
                  {projects.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
              </label>
              {projectsCursor && (
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => void moreOptions("project")}
                >
                  加载更多项目
                </Button>
              )}
              <form
                className="flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  void createProject()
                }}
              >
                <Input
                  aria-label="新项目名称"
                  placeholder="新项目名称"
                  value={projectName}
                  onValueChange={setProjectName}
                  disabled={busy}
                  maxLength={255}
                />
                <Button
                  type="submit"
                  variant="outline"
                  disabled={busy || !projectName.trim()}
                >
                  新建项目
                </Button>
              </form>
              {data.project && (
                <>
                  <p className="text-sm">
                    {data.project.name} · 项目修订 {data.project.revision}
                  </p>
                  {selectedSnapshot ? (
                    <div className="space-y-3 rounded-xl border p-3">
                      <p className="text-sm">
                        当前引用
                        {selectedSnapshot.profileVersionId ===
                        data.profile?.currentVersion?.id
                          ? "为资料当前版本"
                          : "有更新可比较"}{" "}
                        · 项目修订 {selectedSnapshot.projectRevision}
                      </p>
                      <FrozenVersion
                        workspaceId={workspaceId}
                        profileId={selectedSnapshot.profileId}
                        version={selectedSnapshot}
                      />
                    </div>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      此项目尚未引用当前资料。
                    </p>
                  )}
                  <ProjectQuoteReview review={data.project.quoteReview??null}/>
                  {data.project.requiredConfirmations.length > 0 && (
                    <p className="rounded-lg bg-amber-500/10 p-3 text-sm">
                      资料输入已变更，需按新输入重新确认：
                      {confirmations(data.project.requiredConfirmations)}
                      。此处采纳不代表制作或收费确认。
                    </p>
                  )}
                  <Button
                    disabled={
                      busy ||
                      data.dirty ||
                      !data.viewing ||
                      data.viewing.schemaVersion !== 2
                    }
                    onClick={() => {
                      setConsent(false)
                      void store.compare()
                    }}
                  >
                    查看差异并准备采纳版本 {data.viewing?.revision ?? "—"}
                  </Button>
                  {data.dirty && (
                    <p className="text-xs text-muted-foreground">
                      请先保存或放弃本地修改，再比较项目差异。
                    </p>
                  )}
                  {data.preview && (
                    <div className="space-y-3 rounded-xl border border-primary/40 bg-primary/5 p-4">
                      <h4 className="font-semibold">
                        采纳前差异 · 目标版本 {data.preview.target.revision}
                      </h4>
                      <dl className="space-y-2 text-sm">
                        {data.preview.fields.map((field) => (
                          <div
                            key={field.field}
                            className="grid gap-1 border-b pb-2 sm:grid-cols-3"
                          >
                            <dt>{fieldLabels[field.field] ?? field.field}</dt>
                            <dd className="break-words text-muted-foreground">
                              原：{text(field.before)}
                            </dd>
                            <dd className="break-words">
                              新：{text(field.after)}
                            </dd>
                          </div>
                        ))}
                      </dl>
                      {!data.preview.fields.length && (
                        <p className="text-sm">字段没有变化。</p>
                      )}
                      <p className="text-sm">
                        文件引用
                        {data.preview.filesChanged ? "已变化" : "没有变化"}
                      </p>
                      {data.preview.filesChanged && (
                        <div className="grid gap-3 sm:grid-cols-2">
                          <div>
                            <p className="mb-2 text-sm">原文件</p>
                            {data.preview.previous?.files.map((f) => (
                              <ImagePreview
                                key={f.fileVersionId}
                                workspaceId={workspaceId}
                                profileId={data.profile!.id}
                                versionId={
                                  data.preview!.previous!.profileVersionId
                                }
                                file={f}
                              />
                            ))}
                          </div>
                          <div>
                            <p className="mb-2 text-sm">新文件</p>
                            {data.preview.target.files.map((f) => (
                              <ImagePreview
                                key={f.fileVersionId}
                                workspaceId={workspaceId}
                                profileId={data.profile!.id}
                                versionId={data.preview!.target.id}
                                file={f}
                              />
                            ))}
                          </div>
                        </div>
                      )}
                      <ProjectQuoteReview preview review={data.preview.quoteReview??null}/>
                      <p className="text-sm">
                        {data.preview.requiredConfirmations.length
                          ? `采纳后需按新输入重新确认：${confirmations(data.preview.requiredConfirmations)}。`
                          : data.preview.quoteReview?.status === "checked" ? "此项目当前没有因采纳而失效的确认。" : "分镜与许可当前没有因采纳而失效的确认；报价关联仍需核对。"}
                      </p>
                      <label className="flex items-start gap-2 text-sm">
                        <input
                          type="checkbox"
                          aria-label="确认采纳差异"
                          checked={consent}
                          disabled={busy}
                          onChange={(e) => setConsent(e.target.checked)}
                          className="mt-1"
                        />
                        <span>
                          我已核对字段和图片差异，确认创建新的项目快照；后续分镜、授权及报价以新输入为准。
                        </span>
                      </label>
                      <Button
                        disabled={busy || !consent}
                        onClick={() => void store.adopt(consent)}
                      >
                        确认采纳此版本
                      </Button>
                      <Button
                        className="ml-2"
                        variant="outline"
                        disabled={busy}
                        onClick={() => {
                          setConsent(false)
                          void store.compare()
                        }}
                      >
                        重新读取差异
                      </Button>
                    </div>
                  )}
                  <details className="space-y-3">
                    <summary className="cursor-pointer text-sm font-medium">
                      历史项目快照（{data.history.length} 条已加载）
                    </summary>
                    <div className="flex flex-wrap gap-2">
                      {data.history.map((s) => (
                        <Button
                          key={s.id}
                          variant={
                            historical?.id === s.id ? "default" : "outline"
                          }
                          size="sm"
                          onClick={() => setHistorical(s)}
                        >
                          修订 {s.projectRevision} · {text(s.data.name)}
                        </Button>
                      ))}
                    </div>
                    {historical && (
                      <FrozenVersion
                        key={historical.id}
                        workspaceId={workspaceId}
                        profileId={historical.profileId}
                        version={historical}
                      />
                    )}
                    {data.historyCursor && (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() => void store.moreHistory()}
                      >
                        加载更早快照
                      </Button>
                    )}
                  </details>
                </>
              )}
            </section>
          </section>
        </div>
      </main>
    </div>
  )
}
