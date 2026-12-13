"use client";

import React, { useState } from "react";
import { FileArchive, Loader2, Plus, Upload, X, CheckCircle2, AlertCircle } from "lucide-react";

interface CourseUploadModalProps {
  open: boolean;
  onClose: () => void;
  existingCourseId?: number | null;
  onCompleted: () => void;
}

export function CourseUploadModal({ open, onClose, existingCourseId = null, onCompleted }: CourseUploadModalProps) {
  const [code, setCode] = useState("");
  const [title, setTitle] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState(0);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (files.length === 0) return;
    setBusy(true);
    setError(null);
    setProgress(0.05);
    setStatusMsg("Uploading files...");

    try {
      const fd = new FormData();
      if (existingCourseId) {
        fd.append("course_id", String(existingCourseId));
      } else {
        fd.append("course_code", code.trim() || "CUSTOM");
        fd.append("course_title", title.trim() || code.trim() || "Custom Course");
      }
      files.forEach((f) => fd.append("files", f));

      const res = await fetch("/api/uploads/course", { method: "POST", body: fd });
      if (!res.ok) throw new Error(`Upload failed (${res.status})`);
      const { job_id } = (await res.json()) as { job_id: string };

      const es = new EventSource(`/api/uploads/jobs/${job_id}/stream`);
      es.onmessage = (evt) => {
        try {
          const data = JSON.parse(evt.data);
          setProgress(Number(data.progress || 0));
          setStatusMsg(String(data.message || ""));
          if (data.status === "completed") {
            es.close();
            setBusy(false);
            onCompleted();
            setTimeout(() => {
              onClose();
              setFiles([]);
              setCode("");
              setTitle("");
              setStatusMsg(null);
            }, 600);
          } else if (data.status === "failed") {
            es.close();
            setBusy(false);
            setError(data.error || "Background ingestion failed");
          }
        } catch {
          // ignore
        }
      };
      es.onerror = () => {
        es.close();
        setBusy(false);
      };
    } catch (err) {
      setError(err instanceof Error ? err.message : "Upload error");
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-[1px]">
      <div className="w-full max-w-lg rounded-2xl border border-slate-200 bg-white p-6 shadow-2xl space-y-4 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex items-center justify-between border-b border-slate-100 pb-3 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <Plus className="h-5 w-5 text-blue-600 dark:text-blue-400" />
            <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">
              {existingCourseId ? "Upload Course Materials" : "Add a Course (+)"}
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3 text-xs">
          {!existingCourseId && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">Course Code</label>
                <input
                  required
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  placeholder="e.g., DD2424"
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                />
              </div>
              <div>
                <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">Course Name</label>
                <input
                  required
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g., Deep Learning in Data Science"
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                />
              </div>
            </div>
          )}

          <div>
            <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">
              Upload .zip archive or .pdf, .mp4, .mp3, .docx, .pptx, .md files
            </label>
            <label className="flex flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed border-slate-300 bg-slate-50 p-6 text-center hover:border-blue-400 cursor-pointer dark:border-slate-700 dark:bg-slate-950/60 dark:hover:border-blue-500">
              <FileArchive className="h-7 w-7 text-blue-600 dark:text-blue-400" />
              <span className="font-medium text-slate-700 dark:text-slate-200">
                {files.length > 0 ? `${files.length} file(s) selected` : "Click to select course archive or media files"}
              </span>
              <span className="text-[11px] text-slate-400">
                Background worker unpacks ZIPs, extracts PDF TOCs, crops exercises, and transcribes lectures locally.
              </span>
              <input
                type="file"
                multiple
                accept=".zip,.pdf,.mp4,.mp3,.wav,.m4a,.docx,.pptx,.md,.txt"
                className="hidden"
                onChange={(e) => setFiles(Array.from(e.target.files || []))}
              />
            </label>
          </div>

          {statusMsg && (
            <div className="space-y-1.5 rounded-lg border border-blue-200 bg-blue-50 p-3 dark:border-blue-900 dark:bg-blue-950/40">
              <div className="flex items-center justify-between text-blue-900 dark:text-blue-200 font-medium">
                <span className="inline-flex items-center gap-1.5">
                  {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />}
                  {statusMsg}
                </span>
                <span className="font-mono">{Math.round(progress * 100)}%</span>
              </div>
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

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-slate-200 px-3.5 py-2 font-semibold text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={files.length === 0 || busy}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 font-semibold text-white hover:bg-blue-700 disabled:opacity-40"
            >
              {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Upload className="h-3.5 w-3.5" />}
              Ingest Course
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
