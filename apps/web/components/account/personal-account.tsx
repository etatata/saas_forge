"use client"

import { Suspense, useEffect, useRef, useState, type FormEvent } from "react"
import Image from "next/image"
import { ImagePlus, ShieldCheck, UserRound } from "lucide-react"

import { AuthPanel } from "@/components/auth/auth-panel"
import { UserSidebar } from "@/components/user-sidebar"
import { LocaleSwitcher } from "@/components/locale-switcher"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useTranslations } from "@/lib/intl-hooks"
import { localeAuthPath } from "@/lib/locale-auth"
import { resolveLocale } from "@/lib/i18n"
import { userAppPath } from "@/lib/user-surface"
import { AuthError } from "../../../../packages/api-client/src/auth"
import {
  getPersonalProfile,
  savePersonalProfile,
  uploadPersonalAvatar,
  type PersonalProfile,
} from "../../../../packages/api-client/src/profile"

type AccountAction = "save" | "avatar" | "refresh"
type Translate = (key: string, values?: Record<string, string | number>) => string

function failureMessage(t: Translate, reason: unknown, fallback: string) {
  if (reason instanceof AuthError) {
    try {
      return t(`errors.${reason.code}`)
    } catch {
      return t(`errors.${fallback}`)
    }
  }
  return t(`errors.${fallback}`)
}

export function PersonalAccount({ locale, enabledLocales }: { locale: string; enabledLocales: readonly string[] }) {
  const t = useTranslations("account") as Translate
  const currentLocale = resolveLocale(locale)
  const [profile, setProfile] = useState<PersonalProfile | null>(null)
  const [nickname, setNickname] = useState("")
  const [file, setFile] = useState<File | null>(null)
  const [pending, setPending] = useState(true)
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const fileInput = useRef<HTMLInputElement>(null)
  const generation = useRef(0)

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    getPersonalProfile(controller.signal)
      .then(value => {
        if (!active) return
        setProfile(value)
        setNickname(value.nickname)
      })
      .catch(reason => {
        if (active) setError(failureMessage(t, reason, "load"))
      })
      .finally(() => {
        if (active) setPending(false)
      })
    return () => {
      active = false
      controller.abort()
    }
  }, [t])

  useEffect(() => {
    return () => {
      generation.current += 1
    }
  }, [])

  async function perform(action: AccountAction) {
    if (pending) return
    const current = ++generation.current
    setPending(true)
    setError("")
    setNotice("")
    try {
      let next: PersonalProfile
      if (action === "refresh") {
        next = await getPersonalProfile()
      } else if (action === "save") {
        if (!profile) return
        next = await savePersonalProfile({ nickname, uiLocale: "zh-CN", expectedRevision: profile.revision })
      } else {
        if (!profile || !file) return
        if (!["image/png", "image/jpeg"].includes(file.type) || file.size > 5 * 1024 * 1024) {
          setError(t("invalidAvatar"))
          return
        }
        next = await uploadPersonalAvatar(file, profile.revision)
      }
      if (current !== generation.current) return
      setProfile(next)
      if (action === "save") {
        setNickname(next.nickname)
        setNotice(t("profileSaved"))
      } else if (action === "avatar") {
        setFile(null)
        if (fileInput.current) fileInput.current.value = ""
        setNotice(t("avatarUpdated"))
      } else if (!profile) {
        setNickname(next.nickname)
        setNotice(t("profileLoaded"))
      } else {
        setNotice(t("profileRefreshed"))
      }
    } catch (reason) {
      if (current !== generation.current) return
      setError(failureMessage(t, reason, action === "avatar" ? "avatar" : action === "save" ? "save" : "load"))
      if (reason instanceof AuthError && reason.code === "UNAUTHENTICATED") {
        window.location.replace(localeAuthPath(currentLocale, "login", window.location.pathname))
      }
    } finally {
      if (current === generation.current) setPending(false)
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void perform("save")
  }

  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <UserSidebar locale={currentLocale} section="account" />
      <main className="min-w-0 space-y-7 p-6 lg:p-10">
        <header className="flex flex-wrap items-center justify-between gap-3">
          <span className="text-sm text-muted-foreground">{profile?.email ?? t("title")}</span>
          <a href={userAppPath(currentLocale)} className="text-sm underline">{t("backToWorkspace")}</a>
        </header>
        <div>
          <h1 className="text-3xl font-semibold tracking-tight">{t("title")}</h1>
          <p className="mt-2 text-muted-foreground">{t("description")}</p>
        </div>
        {error && <p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{error}</p>}
        {notice && <p role="status" className="rounded-lg bg-muted p-4 text-sm">{notice}</p>}
        {!profile ? (
          <section className="space-y-4 rounded-xl border p-6">
            <p className="text-sm text-muted-foreground">{pending ? t("loadingProfile") : t("profileUnavailable")}</p>
            <Button variant="outline" disabled={pending} onClick={() => void perform("refresh")}>{t("reloadProfile")}</Button>
          </section>
        ) : (
          <>
            <section className="space-y-6 rounded-xl border p-6">
              <h2 className="text-xl font-semibold">{t("profile")}</h2>
              <div className="grid items-start gap-7 lg:grid-cols-[240px_1fr]">
                <div className="space-y-4">
                  <div className="flex items-center gap-4">
                    {profile.avatarVersion ? (
                      <Image
                        src={`/api/v1/auth/profile/avatar/${encodeURIComponent(profile.avatarVersion)}`}
                        unoptimized
                        referrerPolicy="origin"
                        width={80}
                        height={80}
                        alt={t("currentAvatar")}
                        className="size-20 rounded-full object-cover"
                      />
                    ) : (
                      <span className="grid size-20 place-items-center rounded-full bg-primary/10 text-3xl text-primary" aria-label={t("currentAvatar")}>
                        <UserRound className="size-9" />
                      </span>
                    )}
                    <ImagePlus className="size-5 text-muted-foreground" aria-hidden="true" />
                  </div>
                  <label className="grid gap-2 text-sm">
                    {t("avatar")}
                    <input ref={fileInput} type="file" name="avatar" accept="image/png,image/jpeg" disabled={pending || !profile.avatarUploadEnabled} className="w-full rounded-lg border p-2 text-xs file:mr-2" onChange={event => { setFile(event.currentTarget.files?.[0] ?? null); setNotice("") }} />
                  </label>
                  <p className="text-xs leading-5 text-muted-foreground">{profile.avatarUploadEnabled ? t("avatarHint") : t("avatarUnavailable")}</p>
                  <Button variant="outline" disabled={pending || !file || !profile.avatarUploadEnabled} onClick={() => void perform("avatar")}>{t("uploadAvatar")}</Button>
                </div>
                <form onSubmit={save} className="space-y-4">
                  <label className="grid gap-2 text-sm">{t("nickname")}<Input name="nickname" value={nickname} onValueChange={setNickname} maxLength={160} disabled={pending} autoComplete="nickname" /></label>
                  <p className="text-xs text-muted-foreground">{t("nicknameHint", { count: Array.from(nickname.trim()).length })}</p>
                  <div className="flex flex-wrap gap-3">
                    <Button type="submit" disabled={pending || nickname === profile.nickname || Array.from(nickname.trim()).length > 80}>{t("saveProfile")}</Button>
                    <Button type="button" variant="outline" disabled={pending} onClick={() => void perform("refresh")}>{t("refreshProfile")}</Button>
                  </div>
                </form>
              </div>
            </section>
            <section className="space-y-6 rounded-xl border p-6">
              <h2 className="flex items-center gap-2 text-xl font-semibold"><ShieldCheck className="size-5" aria-hidden="true" />{t("securityAndLanguage")}</h2>
              <div className="space-y-4 border-b pb-6">
                <h3 className="text-sm font-medium">{t("password")}</h3>
                <p className="text-sm text-muted-foreground">{t("passwordHint")}</p>
                <details>
                  <summary className="cursor-pointer text-sm underline">{t("securityDetails")}</summary>
                  <div className="mt-5 max-w-md"><AuthPanel domain="user" locale={currentLocale} /></div>
                </details>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-4">
                <span className="text-sm font-medium">{t("interfaceLanguage")}</span>
                <Suspense fallback={null}>
                  <LocaleSwitcher locale={currentLocale} enabledLocales={enabledLocales} />
                </Suspense>
              </div>
            </section>
          </>
        )}
      </main>
    </div>
  )
}
