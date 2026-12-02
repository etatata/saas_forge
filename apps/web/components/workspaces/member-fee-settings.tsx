"use client"

import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { useTranslations } from "next-intl"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { readMemberFeeLimit, updateMemberFeeLimit, type MemberFeeLimit, type MemberFeeLimitInput, type TeamMember } from "../../../../packages/api-client/src/team"

type Draft = { single: string; monthly: string; reason: string }
const empty: Draft = { single: "", monthly: "", reason: "" }
const integer = /^(0|[1-9][0-9]{0,18})$/
const maxCredits = BigInt("9223372036854775807")
const valid = (value: string) => value === "" || integer.test(value) && BigInt(value) <= maxCredits

export function MemberFeeSettings({ workspaceId, member, onClose, verification }: {
  workspaceId: string
  member: TeamMember
  onClose: () => void
  verification: ReactNode
}) {
  const t = useTranslations("workspace.memberFee")
  const [limits, setLimits] = useState<MemberFeeLimit | null>(null)
  const [draft, setDraft] = useState(empty)
  const [pending, setPending] = useState<{ input: MemberFeeLimitInput; key: string } | null>(null)
  const [revision, reload] = useState(0)
  const [busy, setBusy] = useState(false)
  const [reauth, setReauth] = useState(false)
  const [error, setError] = useState("")

  useEffect(() => {
    const request = new AbortController()
    void readMemberFeeLimit(workspaceId, member.userId, request.signal).then(next => {
      if (request.signal.aborted) return
      setLimits(next)
      setDraft({ single: next.single ?? "", monthly: next.monthly ?? "", reason: "" })
      setError("")
    }).catch(() => {
      if (!request.signal.aborted) setError(t("loadFailed"))
    })
    return () => request.abort()
  }, [workspaceId, member.userId, revision, t])

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!limits || busy || !valid(draft.single) || !valid(draft.monthly) || !draft.reason.trim()) return
    const action = pending ?? {
      key: crypto.randomUUID(),
      input: { expectedRevision: limits.revision, expectedMemberRevision: limits.memberRevision, single: draft.single || null, monthly: draft.monthly || null, reason: draft.reason.trim() },
    }
    setPending(action)
    setBusy(true)
    setError("")
    try {
      await updateMemberFeeLimit(workspaceId, member.userId, action.input, action.key)
      onClose()
    } catch (error) {
      if (error instanceof AuthError && error.code === "REAUTHENTICATION_REQUIRED") {
        setReauth(true)
        setError(t("reauthenticationRequired"))
      } else if (error instanceof AuthError && ["INVALID_INPUT", "CONFLICT", "FORBIDDEN", "NOT_FOUND"].includes(error.code)) {
        setPending(null)
        setError(error.code === "CONFLICT" ? t("conflict") : t("saveFailed"))
      } else {
        setError(t("resultPending"))
      }
    } finally {
      setBusy(false)
    }
  }

  const canSubmit = limits && valid(draft.single) && valid(draft.monthly) && draft.reason.trim()
  return (
    <section aria-labelledby="member-fee-title" className="space-y-3 rounded-xl border p-5">
      <h2 id="member-fee-title" className="font-semibold">{t("title", { member: member.nickname || member.email })}</h2>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {reauth && verification}
      {limits ? <form onSubmit={save} className="space-y-3">
        <p className="text-sm text-muted-foreground">{t("hint")}</p>
        <fieldset disabled={busy || !!pending} className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-2 text-sm">{t("single")}<Input inputMode="numeric" maxLength={19} value={draft.single} onChange={event => setDraft({ ...draft, single: event.target.value })} /></label>
          <label className="grid gap-2 text-sm">{t("monthly")}<Input inputMode="numeric" maxLength={19} value={draft.monthly} onChange={event => setDraft({ ...draft, monthly: event.target.value })} /></label>
          <label className="grid gap-2 text-sm sm:col-span-2">{t("reason")}<Input required maxLength={500} value={draft.reason} onChange={event => setDraft({ ...draft, reason: event.target.value })} /></label>
        </fieldset>
        <Button type="submit" disabled={!canSubmit || busy}>{pending ? t("retryOperation") : t("save")}</Button>
      </form> : !error && <p role="status" className="text-sm">{t("loading")}</p>}
      <div className="flex gap-2">
        {error && !pending && <Button variant="outline" disabled={busy} onClick={() => reload(value => value + 1)}>{t("reload")}</Button>}
        <Button variant="outline" disabled={busy} onClick={onClose}>{t("close")}</Button>
      </div>
    </section>
  )
}
