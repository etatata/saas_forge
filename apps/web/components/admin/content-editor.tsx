"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { siteJSON } from "../../../../packages/api-client/src/auth"
import { useAdminCopy } from "./console-kit"

export function ContentEditor({ locale, kind }: { locale: string; kind: "blog_post" | "documentation" }) {
  const { t } = useAdminCopy(); const [slug,setSlug]=useState(""); const [title,setTitle]=useState(""); const [body,setBody]=useState(""); const [message,setMessage]=useState(""); const [preview,setPreview]=useState(false); const [busy,setBusy]=useState(false)
  async function save(){setBusy(true);setMessage("");try{await siteJSON("admin","/api/v1/admin/content/draft","POST",{kind,locale,slug,title,body:{markdown:body},seo:{title}},{});setMessage(t("content.saved"))}catch{setMessage(t("content.failed"))}finally{setBusy(false)}}
  return <section className="mx-auto max-w-4xl space-y-5"><header><h1 className="text-2xl font-semibold">{kind==="blog_post"?t("content.blogTitle"):t("content.docsTitle")}</h1><p className="text-sm text-muted-foreground">{t("content.description")}</p></header><div className="grid gap-4"><label className="grid gap-2">{t("content.slug")}<Input value={slug} onChange={e=>setSlug(e.target.value)} /></label><label className="grid gap-2">{t("content.title")}<Input value={title} onChange={e=>setTitle(e.target.value)} /></label><label className="grid gap-2">{t("content.body")}<Textarea rows={16} value={body} onChange={e=>setBody(e.target.value)} /></label></div><div className="flex flex-wrap gap-2"><Button variant="outline" onClick={()=>setPreview(v=>!v)}>{preview?t("content.edit"):t("content.preview")}</Button><Button disabled={busy||!slug||!title} onClick={()=>void save()}>{t("content.save")}</Button></div>{preview&&<article className="rounded-xl border p-6 whitespace-pre-wrap">{body}</article>}{message&&<p role="status">{message}</p>}</section>
}
