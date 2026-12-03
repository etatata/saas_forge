"use client"

import { useState } from "react"
import { siteJSON } from "../../../../packages/api-client/src/auth"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { Textarea } from "@/components/ui/textarea"
import { useAdminCopy, useStepUp } from "./console-kit"

type ContentKind = "blog_post" | "documentation"

export function ContentEditor({ locale, kind }: { locale: string; kind: ContentKind }) {
  const { t } = useAdminCopy()
  const step = useStepUp()
  const [selectedLocale, setSelectedLocale] = useState(locale === "en-US" ? "en-US" : "zh-CN")
  const [slug, setSlug] = useState("")
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [seoTitle, setSeoTitle] = useState("")
  const [seoDescription, setSeoDescription] = useState("")
  const [ogTitle, setOgTitle] = useState("")
  const [ogDescription, setOgDescription] = useState("")
  const [ogImage, setOgImage] = useState("")
  const [message, setMessage] = useState("")
  const [preview, setPreview] = useState(false)
  const [busy, setBusy] = useState(false)

  async function action(path: string, payload: Record<string, unknown>, notice: string, requiresStepUp = true) {
    if (busy) return
    setBusy(true)
    setMessage("")
    try {
      const request = () => siteJSON("admin", path, "POST", payload, {})
      await (requiresStepUp ? step.run(request) : request())
      setMessage(notice)
    } catch {
      setMessage(t("content.failed"))
    } finally {
      setBusy(false)
    }
  }

  function seoPayload() {
    const seo: Record<string, string> = { title: seoTitle, description: seoDescription, ogTitle, ogDescription }
    if (ogImage.trim()) seo.ogImage = ogImage.trim()
    return seo
  }

  function publish() {
    return action(
      "/api/v1/admin/content/publish",
      { kind, locale: selectedLocale, slug, title, body: { markdown: body }, seo: seoPayload() },
      t("content.published"),
      false
    )
  }

  function archive() {
    if (!window.confirm(t("content.archiveConfirm"))) return
    return action(
      "/api/v1/admin/content/withdraw",
      { kind, locale: selectedLocale, slug, confirmed: true },
      t("content.archived")
    )
  }

  const heading = kind === "blog_post" ? t("content.blogTitle") : t("content.docsTitle")
  const canPublish = !busy && slug.trim() !== "" && title.trim() !== "" && body.trim() !== ""
  const canArchive = !busy && slug.trim() !== ""

  return (
    <section className="mx-auto max-w-4xl space-y-5">
      <header>
        <h1 className="text-2xl font-semibold">{heading}</h1>
        <p className="text-sm text-muted-foreground">{t("content.description")}</p>
      </header>

      <div className="grid gap-4">
        <label className="grid gap-2">
          {t("content.localeLabel")}
          <NativeSelect value={selectedLocale} onChange={event => setSelectedLocale(event.target.value)}>
            <NativeSelectOption value="zh-CN">{t("content.locale.zhCN")}</NativeSelectOption>
            <NativeSelectOption value="en-US">{t("content.locale.enUS")}</NativeSelectOption>
          </NativeSelect>
        </label>
        <label className="grid gap-2">
          {t("content.slug")}
          <Input value={slug} onChange={event => setSlug(event.target.value)} required />
        </label>
        <label className="grid gap-2">
          {t("content.title")}
          <Input value={title} onChange={event => setTitle(event.target.value)} required />
        </label>
        <label className="grid gap-2">
          {t("content.body")}
          <Textarea rows={16} value={body} onChange={event => setBody(event.target.value)} required />
        </label>
        <fieldset className="grid gap-4 rounded-xl border p-4">
          <legend className="px-1 text-sm font-medium">{t("content.seo")}</legend>
          <label className="grid gap-2">
            {t("content.seoTitle")}
            <Input value={seoTitle} onChange={event => setSeoTitle(event.target.value)} />
          </label>
          <label className="grid gap-2">
            {t("content.seoDescription")}
            <Textarea rows={3} value={seoDescription} onChange={event => setSeoDescription(event.target.value)} />
          </label>
          <label className="grid gap-2">
            {t("content.ogTitle")}
            <Input value={ogTitle} onChange={event => setOgTitle(event.target.value)} />
          </label>
          <label className="grid gap-2">
            {t("content.ogDescription")}
            <Textarea rows={3} value={ogDescription} onChange={event => setOgDescription(event.target.value)} />
          </label>
          <label className="grid gap-2">
            {t("content.ogImage")}
            <Input value={ogImage} onChange={event => setOgImage(event.target.value)} placeholder="/media/" />
          </label>
        </fieldset>
      </div>

      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => setPreview(value => !value)}>
          {preview ? t("content.edit") : t("content.preview")}
        </Button>
        <Button type="button" disabled={!canPublish} onClick={() => void publish()}>
          {t("content.publish")}
        </Button>
        <Button type="button" variant="destructive" disabled={!canArchive} onClick={() => void archive()}>
          {t("content.archive")}
        </Button>
      </div>

      {preview && <article className="rounded-xl border p-6 whitespace-pre-wrap">{body}</article>}
      {message && <p role="status">{message}</p>}
      {step.dialog}
    </section>
  )
}
