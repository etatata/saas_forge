"use client"
import { useCallback, useEffect, useEffectEvent, useRef, useState, type FormEvent, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError, authRequest } from "../../../../packages/api-client/src/auth"
import { runWithStepUp } from "../../../../packages/api-client/src/admin-console"
import { useSafeTranslations } from "@/lib/intl-hooks"
import { useLocale } from "next-intl"

type Translate = (key: string) => string
type MessageParams = Record<string, string | number | boolean | null | undefined>

export function errorMessage(error: unknown, _locale = "zh-CN", translate?: Translate) {
  const code = error instanceof AuthError ? error.code : "SERVICE_UNAVAILABLE"
  return translate?.(`errors.${code}`) ?? `errors.${code}`
}
export function formatTime(value: string | null | undefined, locale = "zh-CN") {
  return value ? new Date(value).toLocaleString(locale, { hour12: false }) : "—"
}
export function permissionLabel(permission: string, _localeOrIndex: string | number = "zh-CN", translate?: Translate) {
  const translated = translate?.(`permissions.${permission}`)
  return translated && translated !== `permissions.${permission}` ? translated : permission
}

export function accountEnumLabel(group: "role" | "invitationStatus" | "invitationKind" | "ledger" | "audit", value: string, translate: Translate) {
  const key = `accounts.${group}.${value}`
  const translated = translate(key)
  return translated === key || translated === `business.${key}` ? value : translated
}

export function useAdminCopy(requestedLocale?: string) {
  const activeLocale = useLocale()
  const locale = requestedLocale ?? activeLocale
  const nextT = useSafeTranslations("admin")
  const translate = (key: string, params?: MessageParams) => nextT(key, params as Record<string, string | number | Date> | undefined)
  const t = (key: string, params?: MessageParams) => {
    const namespace = /^(auth|common|errors|navigation|permissions)\./.test(key) ? key : `business.${key}`
    return translate(namespace, params)
  }
  const common = (key: string, params?: MessageParams) => translate(`common.${key}`, params)
  const auth = (key: string, params?: MessageParams) => translate(`auth.${key}`, params)
  return { locale, t, common, auth, translate }
}

type Load<T> = { status: "loading" } | { status: "ready"; data: T } | { status: "error"; message: string } | { status: "forbidden" }

export function useConsoleLoad<T>(load: ((signal: AbortSignal) => Promise<T>) | null, key: string) {
  const { locale, translate } = useAdminCopy()
  const [round, setRound] = useState(0)
  const [result, setResult] = useState<{ token: string; value: Load<T> } | null>(null)
  const token = `${key}#${round}`
  const enabled = load !== null
  const start = useEffectEvent((token: string, signal: AbortSignal) => {
    load?.(signal).then(data => { if (!signal.aborted) setResult({ token, value: { status: "ready", data } }) }, error => {
      if (signal.aborted) return
      setResult({ token, value: error instanceof AuthError && error.code === "FORBIDDEN" ? { status: "forbidden" } : { status: "error", message: errorMessage(error, locale, translate) } })
    })
  })
  useEffect(() => {
    if (!enabled) return
    const request = new AbortController()
    start(token, request.signal)
    return () => request.abort()
  }, [enabled, token])
  const state: Load<T> = result?.token === token ? result.value : { status: "loading" }
  const reload = useCallback(() => setRound(value => value + 1), [])
  const replace = useCallback((data: T) => setResult({ token, value: { status: "ready", data } }), [token])
  return { state, reload, replace }
}

export function Forbidden({ permission, locale: requestedLocale }: { permission: string; locale?: string }) {
  const { locale, common, t } = useAdminCopy(requestedLocale)
  return (
    <div role="alert" className="max-w-xl space-y-2 rounded-xl border p-6">
      <h2 className="font-semibold">{common("forbidden")}</h2>
      <p className="text-sm leading-6 text-muted-foreground">{common("permissionRequired", { permission: permissionLabel(permission, locale, t), code: permission })}</p>
    </div>
  )
}

export function LoadState<T>({ state, permission, locale: requestedLocale, onRetry, children }: { state: Load<T>; permission: string; locale?: string; onRetry: () => void; children: (data: T) => ReactNode }) {
  const { locale, common } = useAdminCopy(requestedLocale)
  if (state.status === "loading") return <p role="status" className="text-sm text-muted-foreground">{common("loading")}</p>
  if (state.status === "forbidden") return <Forbidden permission={permission} locale={locale} />
  if (state.status === "error") return (
    <div role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border border-destructive p-3 text-sm text-destructive">
      {state.message}<Button variant="outline" size="sm" onClick={onRetry}>{common("retry")}</Button>
    </div>
  )
  return <>{children(state.data)}</>
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">{children}</p>
}

export function Detail({ label, children }: { label: string; children: ReactNode }) {
  return <div className="grid gap-1"><dt className="text-xs text-muted-foreground">{label}</dt><dd className="text-sm break-all">{children}</dd></div>
}

export function Badge({ tone = "default", children }: { tone?: "default" | "warning" | "muted"; children: ReactNode }) {
  const tones = { default: "bg-primary/10 text-primary", warning: "bg-destructive/10 text-destructive", muted: "bg-muted text-muted-foreground" }
  return <span className={`inline-flex rounded-md px-2 py-0.5 text-xs font-medium ${tones[tone]}`}>{children}</span>
}

export function SearchBar({ placeholder, initial, onSearch, hint }: { placeholder: string; initial: string; onSearch: (query: string) => void; hint: string }) {
  const { common } = useAdminCopy()
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    onSearch(String(new FormData(event.currentTarget).get("q") ?? "").trim())
  }
  return (
    <form role="search" onSubmit={submit} className="space-y-1">
      <div className="flex max-w-xl flex-wrap items-center gap-2">
        <Input key={initial} className="min-w-32 flex-1" name="q" defaultValue={initial} placeholder={placeholder} aria-label={placeholder} maxLength={254} />
        <Button type="submit" variant="outline" size="field">{common("search")}</Button>
        {initial && <Button type="button" variant="ghost" size="field" onClick={() => onSearch("")}>{common("clear")}</Button>}
      </div>
      <p className="text-xs text-muted-foreground">{hint}</p>
    </form>
  )
}

function StepUpDialog({ onDone }: { onDone: (ok: boolean) => void }) {
  const { locale, common, auth, translate } = useAdminCopy()
  const dialog = useRef<HTMLDialogElement>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  useEffect(() => { dialog.current?.showModal() }, [])
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const data = new FormData(event.currentTarget)
    setPending(true); setError("")
    try {
      await authRequest("admin", "reauth", { password: String(data.get("password") ?? ""), code: String(data.get("code") ?? "") })
      onDone(true)
    } catch (reason) { setError(errorMessage(reason, locale, translate)); setPending(false) }
  }
  return (
    <dialog ref={dialog} aria-labelledby="step-up-title" onCancel={event => { event.preventDefault(); if (!pending) onDone(false) }} className="m-auto w-full max-w-sm rounded-xl border bg-card p-6 text-card-foreground shadow-lg backdrop:bg-black/40">
      <form onSubmit={submit} className="space-y-4">
        <h2 id="step-up-title" className="text-lg font-semibold">{auth("reauth")}</h2>
        <p className="text-sm leading-6 text-muted-foreground">{common("stepUpDescription")}</p>
        {error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{error}</p>}
        <label className="grid gap-2 text-sm">{auth("currentPassword")}<Input name="password" type="password" autoComplete="current-password" required maxLength={72} disabled={pending} /></label>
        <label className="grid gap-2 text-sm">{auth("freshCode")}<Input name="code" autoComplete="one-time-code" required inputMode="numeric" pattern="[0-9]{6}" maxLength={6} disabled={pending} /></label>
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" disabled={pending} onClick={() => onDone(false)}>{common("cancel")}</Button>
          <Button type="submit" disabled={pending}>{pending ? auth("working") : auth("reauth")}</Button>
        </div>
      </form>
    </dialog>
  )
}

export function useStepUp() {
  const [request, setRequest] = useState<((ok: boolean) => void) | null>(null)
  const active = useRef(true)
  const waiting = useRef<((ok: boolean) => void) | null>(null)
  useEffect(() => {
    active.current = true
    return () => { active.current = false; waiting.current?.(false); waiting.current = null }
  }, [])
  const prompt = useCallback(() => {
    if (!active.current) return Promise.resolve(false)
    return new Promise<boolean>(resolve => { waiting.current?.(false); waiting.current = resolve; setRequest(() => resolve) })
  }, [])
  const run = useCallback(<T,>(action: () => Promise<T>) => runWithStepUp(action, prompt), [prompt])
  const dialog = request ? <StepUpDialog onDone={ok => { if (!active.current || waiting.current !== request) return; waiting.current = null; request(ok); setRequest(null) }} /> : null
  return { run, dialog }
}

export function ReasonAction({ label, confirmLabel, description, destructive, optionalReason, run, onSubmit }: {
  label: string; confirmLabel: string; description: string; destructive?: boolean; optionalReason?: boolean
  run: <T>(action: () => Promise<T>) => Promise<T>; onSubmit: (reason: string) => Promise<void>
}) {
  const { locale, common, translate } = useAdminCopy()
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const reason = String(new FormData(event.currentTarget).get("reason") ?? "").trim()
    setPending(true); setError("")
    try { await run(() => onSubmit(reason)); setOpen(false) } catch (reason) {
      if (!(reason instanceof AuthError && reason.code === "REAUTHENTICATION_REQUIRED")) setError(errorMessage(reason, locale, translate))
      else setError(common("reauthenticationCancelled"))
    } finally { setPending(false) }
  }
  if (!open) return <Button variant={destructive ? "destructive" : "outline"} onClick={() => { setOpen(true); setError("") }}>{label}</Button>
  return (
    <form onSubmit={submit} className="w-full max-w-md space-y-3 rounded-lg border p-4">
      <p className="text-sm leading-6">{description}</p>
      <label className="grid gap-2 text-sm">{optionalReason ? common("noteOptional") : common("reasonRequired")}
        <Input name="reason" required={!optionalReason} maxLength={200} disabled={pending} placeholder={optionalReason ? common("reasonExampleOptional") : common("reasonExampleRequired")} />
      </label>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={pending}>{pending ? common("processing") : confirmLabel}</Button>
        <Button type="button" variant="ghost" disabled={pending} onClick={() => setOpen(false)}>{common("cancel")}</Button>
      </div>
    </form>
  )
}
