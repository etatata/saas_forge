"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { AuthError } from "../../../../packages/api-client/src/auth";
import {
  createWorkspaceFilesAPI,
  putFileGrant,
  type WorkspaceFile,
} from "../../../../packages/api-client/src/workspace-files";

const copy = {
  "en-US": {
    title: "Workspace files",
    select: "Choose file",
    upload: "Upload",
    cancel: "Cancel upload",
    refresh: "Refresh",
    empty: "No files yet.",
    preview: "Preview",
    play: "Play",
    download: "Download",
    remove: "Delete",
    confirm: "Delete this file?",
    close: "Close preview",
    missing: "This file is missing from the current storage. Retry after it has been restored.",
    maintenance: "File storage is under maintenance. Try again later.",
    failure: "The file operation failed. Try again.",
    integrity: "File verification failed. Select the original file and try again.",
    ready: "Upload complete.",
    load: "Loading files…",
  },
  "zh-CN": {
    title: "空间文件",
    select: "选择文件",
    upload: "上传",
    cancel: "取消上传",
    refresh: "刷新",
    empty: "暂无文件。",
    preview: "预览",
    play: "播放",
    download: "下载",
    remove: "删除",
    confirm: "确认删除此文件？",
    close: "关闭预览",
    missing: "当前存储缺少此文件，请在管理员补齐后重试。",
    maintenance: "文件存储维护中，请稍后重试。",
    failure: "文件操作失败，请重试。",
    integrity: "文件校验失败，请选择原文件重试。",
    ready: "上传完成。",
    load: "正在读取文件…",
  },
};

export function WorkspaceFiles({ workspaceId, locale }: { workspaceId: string; locale?: string }) {
  const t = locale === "en-US" ? copy["en-US"] : copy["zh-CN"];
  const api = useMemo(() => createWorkspaceFilesAPI(workspaceId), [workspaceId]);
  const [files, setFiles] = useState<WorkspaceFile[] | null>(null);
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<{ file: WorkspaceFile; url: string } | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState(0);
  const lifetime = useRef<AbortController | null>(null);
  const transfer = useRef<AbortController | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  function message(e: unknown) {
    if (e instanceof AuthError) {
      if (e.code === "FILE_MISSING") return t.missing;
      if (e.code === "STORAGE_MAINTENANCE") return t.maintenance;
      if (e.code === "FILE_INTEGRITY") return t.integrity;
    }
    return t.failure;
  }
  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    void api
      .list(controller.signal)
      .then((result) => setFiles(result.items))
      .catch(() => {
        if (!controller.signal.aborted) setError(t.failure);
      });
    return () => {
      controller.abort();
      transfer.current?.abort();
    };
  }, [api, t]);
  async function refresh() {
    setError("");
    const result = await api.list(lifetime.current?.signal);
    setFiles(result.items);
  }
  async function upload() {
    if (!file || transfer.current) return;
    const controller = new AbortController();
    transfer.current = controller;
    setBusy(true);
    setProgress(0);
    setError("");
    setNotice("");
    try {
      const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
      const sha256 = Array.from(new Uint8Array(digest), (n) => n.toString(16).padStart(2, "0")).join("");
      const receipt = await api.create(
        { name: file.name, size: file.size, contentType: file.type || "application/octet-stream", sha256 },
        crypto.randomUUID(),
        controller.signal,
      );
      if (receipt.mode !== "single" || !receipt.grant) throw new Error("Invalid single upload");
      await putFileGrant(receipt.grant, file, controller.signal);
      await api.complete(receipt.id, [], controller.signal);
      setProgress(100);
      setNotice(t.ready);
      setFile(null);
      if (fileInput.current) fileInput.current.value = "";
      await refresh();
    } catch (e) {
      if (!controller.signal.aborted) setError(message(e));
    } finally {
      transfer.current = null;
      setBusy(false);
    }
  }
  async function act(item: WorkspaceFile, intent: "preview" | "download" | "delete") {
    setError("");
    setNotice("");
    try {
      if (intent === "delete") {
        if (!window.confirm(t.confirm)) return;
        await api.remove(item.id, lifetime.current?.signal);
        if (preview?.file.id === item.id) setPreview(null);
        await refresh();
      } else {
        const { url } = await api.access(item.id, intent, lifetime.current?.signal);
        if (intent === "preview") setPreview({ file: item, url });
        else {
          const link = document.createElement("a");
          link.href = url;
          link.download = item.name;
          link.rel = "noreferrer";
          link.click();
        }
      }
    } catch (e) {
      setError(message(e));
    }
  }
  return (
    <section aria-labelledby="workspace-files-title" className="space-y-4 rounded-xl border p-6">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="workspace-files-title" className="font-semibold">
          {t.title}
        </h2>
        <Button variant="outline" onClick={() => void refresh().catch((e) => setError(message(e)))}>
          {t.refresh}
        </Button>
      </header>
      <div className="flex flex-wrap items-center gap-3">
        <label>
          {t.select}{" "}
          <input
            type="file"
            ref={fileInput}
            disabled={busy}
            onChange={(e) => setFile(e.target.files?.[0] ?? null)}
          />
        </label>
        <Button disabled={!file || busy} onClick={() => void upload()}>
          {t.upload}
        </Button>
        {busy && (
          <>
            <progress value={progress} max={100} aria-label={t.upload} />
            <Button variant="outline" onClick={() => transfer.current?.abort()}>
              {t.cancel}
            </Button>
          </>
        )}
      </div>
      {error && <p role="alert">{error}</p>}
      {notice && <p role="status">{notice}</p>}
      {files === null ? (
        !error && <p role="status">{t.load}</p>
      ) : files.length === 0 ? (
        <p>{t.empty}</p>
      ) : (
        <ul className="divide-y">
          {files.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center gap-3 py-2">
              <span className="mr-auto break-all">{item.name}</span>
              {/^(image\/(png|jpeg|gif|webp|avif)|video\/)/.test(item.contentType) && (
                <Button variant="outline" onClick={() => void act(item, "preview")}>
                  {item.contentType.startsWith("video/") ? t.play : t.preview}
                </Button>
              )}
              <Button variant="outline" onClick={() => void act(item, "download")}>
                {t.download}
              </Button>
              <Button variant="outline" onClick={() => void act(item, "delete")}>
                {t.remove}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {preview && (
        <div className="space-y-2">
          <Button variant="outline" onClick={() => setPreview(null)}>
            {t.close}
          </Button>
          {preview.file.contentType.startsWith("video/") ? (
            <video
              className="max-h-96 max-w-full"
              controls
              preload="metadata"
              src={preview.url}
              aria-label={preview.file.name}
            />
          ) : (
            <img
              className="max-h-96 max-w-full"
              src={preview.url}
              alt={preview.file.name}
              referrerPolicy="no-referrer"
            />
          )}
        </div>
      )}
    </section>
  );
}
