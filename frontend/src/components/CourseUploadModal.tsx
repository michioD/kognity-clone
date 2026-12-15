"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { FolderOpen, FileArchive, Loader2, Plus, Upload, X, CheckCircle2, AlertCircle } from "lucide-react";

import { prepareFolder, sendMaterials } from "@/lib/folderUpload";
import type { CourseDocumentOut } from "@/lib/api";
import { Dialog } from "./Dialog";

interface CourseUploadModalProps {
  open: boolean;
  onClose: () => void;
  documents?: CourseDocumentOut[];
  existingCourseId?: number | null;
  onCompleted: () => void;
  topicId?: number | null;
}

export function CourseUploadModal({ open, onClose, existingCourseId = null, documents = [], topicId = null, onCompleted }: CourseUploadModalProps) {
  const [code, setCode] = useState("");
  const [title, setTitle] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState(0);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [transferDetail, setTransferDetail] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [indexing, setIndexing] = useState(false);
  const preparation = useRef<ReturnType<typeof prepareFolder> | null>(null);
  const controller = useRef<AbortController | null>(null);
  const stream = useRef<EventSource | null>(null);
  const totalBytes = useMemo(() => files.reduce((sum, f) => sum + f.size, 0), [files]);

  function formatBytes(bytes: number) {
    if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function releaseFiles() {
    controller.current?.abort();
    preparation.current = null;
    setFiles([]);
  }

  useEffect(() => () => {
    controller.current?.abort();
    stream.current?.close();
  }, []);

  function selectFiles(files: FileList | null) {
    const all = Array.from(files || []);
    const selected = all.filter(f => /\.(zip|pdf|mp4|mp3|wav|m4a|docx|pptx|md|txt)$/i.test(f.name)
      && !f.webkitRelativePath.split("/").some(part => part.startsWith(".")));
    controller.current?.abort();
    controller.current = new AbortController();
    preparation.current = prepareFolder(selected, documents, controller.current.signal);
    setFiles(selected);
    setProgress(0);
    setTransferDetail(null);
    setError(selected.length ? null : "No supported course materials found.");
    setStatusMsg(null);

  }

  useEffect(() => {
    if (!open && !busy) {
      setProgress(0);
      setStatusMsg(null);
    }
  }, [open, busy]);

  if (!open) return indexing || error ? (
    <div role="status" className="fixed bottom-4 right-4 z-40 max-w-xs rounded-xl border bg-white p-3 text-sm shadow-lg dark:bg-slate-900">
      {error || statusMsg}
      {error && <button type="button" className="ml-2 underline" onClick={()=>setError(null)}>Dismiss</button>}
    </div>
  ) : null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || progress === 1 && statusMsg || (existingCourseId ? !files.length : !code.trim() || !title.trim())) return;
    setBusy(true);
    setError(null);
    setProgress(0);
    setStatusMsg(files.length ? "Uploading files…" : "Creating course…");

    try {
      if (!existingCourseId && files.length === 0) {
        const res = await fetch("/api/courses", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code: code.trim(), title: title.trim() }) });
        if (!res.ok) throw new Error(`Could not create course (${res.status})`);
        setBusy(false); onCompleted(); onClose(); setCode(""); setTitle(""); setStatusMsg(null); return;
      }
      const fields: Record<string, string> = existingCourseId
        ? { course_id: String(existingCourseId) }
        : { course_code: code.trim(), course_title: title.trim() };
      if (topicId) fields.topic_id = String(topicId);
      setStatusMsg("Preparing files…");
      const folder = await preparation.current;
      setStatusMsg("Uploading materials…");
      setTransferDetail(null);
      const job = await sendMaterials(fields, files, folder, transfer => {
        setProgress(transfer.fraction);
        const rate = transfer.bytesPerSecond > 0 ? ` · ${formatBytes(transfer.bytesPerSecond)}/s` : "";
        setTransferDetail(transfer.stalled
          ? `${formatBytes(transfer.loaded)} of ${formatBytes(transfer.total)} sent · waiting for the connection`
          : `${formatBytes(transfer.loaded)} of ${formatBytes(transfer.total)} sent${rate}`);
      });
      releaseFiles();
      setIndexing(true);
      setStatusMsg("Upload complete · indexing materials…");
      setTransferDetail(null);
      setProgress(0);
      const es = new EventSource(`/api/uploads/jobs/${job}/stream`);
      stream.current = es;
      es.onmessage = (event) => {
        const data = JSON.parse(event.data);
        setProgress(Number(data.progress || 0));
        setStatusMsg(data.message);
        if (data.status === "queued" || data.status === "running") return;
        es.close();
        setIndexing(false);
        setBusy(false);
        onCompleted();
        if (data.status === "completed") {
          setCode("");
          setTitle("");
          if (data.result?.local_only) {
            setStatusMsg(data.message + " Local extraction only. Configure a model in settings for AI placement and Typst transcription.");
          }
        } else {
          setProgress(0);
          setStatusMsg(null);
          setTransferDetail(null);
          setError(data.error || "Could not finish indexing materials.");
        }
      };
      es.onerror = () => {
        setStatusMsg("Reconnecting to background job…");
      };
    } catch (err) {
      setStatusMsg(null);
      setTransferDetail(null);
      setError(err instanceof Error ? err.message : "Upload error");
      setBusy(false);
    }
  };

  function dismiss() {
    if (indexing) {
      onClose();
      return;
    }
    releaseFiles();
    setProgress(0);
    setTransferDetail(null);
    setCode("");
    setTitle("");
    setError(null);
    setStatusMsg(null);
    onClose();
  }

  const complete = !busy && progress === 1 && !!statusMsg;
  return (
    <Dialog title={existingCourseId ? "Upload materials" : "Add a course"} busy={busy && !indexing} onClose={dismiss}>
      <form onSubmit={handleSubmit} className="space-y-5 text-sm">
        {!complete && !existingCourseId && (
          <div className="grid gap-3">
            <label className="field">Course code
              <input required data-focus disabled={busy} value={code} onChange={e => setCode(e.target.value)} placeholder="e.g. DD2424" />
            </label>
            <label className="field">Course name
              <input required disabled={busy} value={title} onChange={e => setTitle(e.target.value)} placeholder="e.g. Deep Learning" />
            </label>
          </div>
        )}
        <fieldset hidden={complete} disabled={busy}>
          <legend className="mb-2 font-medium">Study materials {!existingCourseId && <span className="text-[var(--muted)]">(optional)</span>}</legend>
          <div className="grid grid-cols-2 gap-3"
            onDragOver={e => e.preventDefault()}
            onDrop={e => { e.preventDefault(); if (!busy) selectFiles(e.dataTransfer.files); }}>
            {["Files or ZIP", "Entire folder"].map((label, index) => (
              <label key={label} className="study-tag relative flex-col py-5 focus-within:ring-2">
                {index ? <FolderOpen /> : <FileArchive />}
                {label}
                <input type="file" multiple aria-label={label}
                  {...(index ? {webkitdirectory: ""} : {accept: ".zip,.pdf,.mp4,.mp3,.wav,.m4a,.docx,.pptx,.md,.txt"})}
                  className="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
                  onChange={e => { selectFiles(e.target.files); e.target.value = ""; }} />
              </label>
            ))}
          </div>
          <div className="mt-3 flex items-center gap-2 text-xs text-[var(--muted)]">
            <p>{files.length ?
              `${files[0].webkitRelativePath.split("/")[0] || files[0].name} · ${files.length} ${files.length === 1 ? "file" : "files"} · ${(totalBytes/1048576).toFixed(1)} MB`
              : "Drop files here or choose PDFs, documents, archives, audio or video."}</p>
            {!!files.length && <button className="icon-btn ml-auto shrink-0" type="button" aria-label="Clear files" onClick={releaseFiles}><X size={16}/></button>}
          </div>
        </fieldset>

          {statusMsg && (
            <div className="space-y-1.5 rounded-lg border border-blue-200 bg-blue-50 p-3 dark:border-blue-900 dark:bg-blue-950/40">
              <div className="flex items-center justify-between text-blue-900 dark:text-blue-200 font-medium">
                <span className="inline-flex items-center gap-1.5">
                  {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />}
                  {statusMsg}
                </span>
                <span className="font-mono">{Math.round(progress * 100)}%</span>
              </div>
              {transferDetail && <p className="text-xs text-blue-800/75 dark:text-blue-200/75">{transferDetail}</p>}
              <div className="h-1.5 w-full rounded-full bg-blue-100 dark:bg-slate-800 overflow-hidden">
                <div className="h-full bg-blue-600 transition-all" style={{ width: `${Math.round(progress * 100)}%` }} />
              </div>
            </div>
          )}

          {error && (
            <div className="flex items-center gap-1.5 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-rose-800 dark:border-rose-900 dark:bg-rose-950/60 dark:text-rose-300">
              <AlertCircle className="h-4 w-4 shrink-0" /> {error}
            </div>
          )}

        <div className="flex flex-wrap justify-end gap-2">
          {indexing || complete ? (
            <button type="button" onClick={dismiss} className="btn primary">{indexing ? "Continue in background" : "Done"}</button>
          ) : <>
          <button type="button" disabled={busy} onClick={dismiss} className="btn">Cancel</button>
          <button type="submit" className="btn primary"
            disabled={busy || (existingCourseId ? !files.length : !code.trim() || !title.trim())}>
            {busy ? <Loader2 className="animate-spin" size={16} /> : files.length ? <Upload size={16} /> : <Plus size={16}/>}
            {existingCourseId ? "Upload materials" : files.length ? "Create and upload" : "Create course"}
          </button>
          </>}
        </div>
      </form>
    </Dialog>
  );
}
