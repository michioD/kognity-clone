"use client";

import React, { useState } from "react";
import { Camera, CheckCircle2, Loader2, Upload } from "lucide-react";
import { apiFetch, AttemptOut } from "@/lib/api";
import { MathRenderer } from "./MathRenderer";

interface DiagramUploaderProps {
  problemId: number;
  activeSeconds: number;
  onGraded: (attempt: AttemptOut) => void;
  onStageChange?: (stage: "idle" | "transcribe" | "agent1") => void;
}

async function downscaleImageForUpload(file: File): Promise<File> {
  if (typeof document === "undefined" || file.size <= 400_000) return file;
  try {
    const url = URL.createObjectURL(file);
    try {
      const img = await new Promise<HTMLImageElement>((resolve, reject) => {
        const el = new Image();
        el.onload = () => resolve(el);
        el.onerror = reject;
        el.src = url;
      });
      const maxDim = 1600;
      const longest = Math.max(img.naturalWidth, img.naturalHeight);
      if (!longest || (longest <= maxDim && file.size <= 900_000)) return file;
      const scale = Math.min(1, maxDim / longest);
      const w = Math.max(1, Math.round(img.naturalWidth * scale));
      const h = Math.max(1, Math.round(img.naturalHeight * scale));
      const canvas = document.createElement("canvas");
      canvas.width = w;
      canvas.height = h;
      const ctx = canvas.getContext("2d");
      if (!ctx) return file;
      ctx.drawImage(img, 0, 0, w, h);
      const blob = await new Promise<Blob | null>(res => canvas.toBlob(res, "image/jpeg", 0.85));
      if (!blob || blob.size >= file.size) return file;
      const stem = file.name.replace(/\.[^.]+$/, "") || "submission";
      return new File([blob], `${stem}.jpg`, { type: "image/jpeg" });
    } finally {
      URL.revokeObjectURL(url);
    }
  } catch {
    return file;
  }
}

export function DiagramUploader({
  problemId,
  activeSeconds,
  onGraded,
  onStageChange,
}: DiagramUploaderProps) {
  const [file, setFile] = useState<File | null>(null);
  const [pendingAttempt, setPendingAttempt] = useState<AttemptOut | null>(null);
  const [editedMarkdown, setEditedMarkdown] = useState("");
  const [busy, setBusy] = useState<"idle" | "transcribing" | "grading">("idle");
  const [error, setError] = useState<string | null>(null);

  const handleTranscribe = async () => {
    if (!file) return;
    setBusy("transcribing");
    setError(null);
    onStageChange?.("transcribe");
    try {
      const preparedFile = await downscaleImageForUpload(file);
      const fd = new FormData();
      fd.append("problem_id", String(problemId));
      fd.append("active_seconds", String(activeSeconds));
      fd.append("file", preparedFile);
      const attempt = await apiFetch<AttemptOut>("/api/grading/photo/transcribe", {
        method: "POST",
        body: fd,
      });
      setPendingAttempt(attempt);
      setEditedMarkdown(attempt.transcription_markdown || "");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Vision transcription failed");
    } finally {
      setBusy("idle");
      onStageChange?.("idle");
    }
  };

  const handleConfirmAndGrade = async () => {
    if (!pendingAttempt) return;
    setBusy("grading");
    setError(null);
    onStageChange?.("agent1");
    try {
      const graded = await apiFetch<AttemptOut>(`/api/grading/photo/${pendingAttempt.id}/confirm`, {
        method: "POST",
        body: JSON.stringify({
          transcription_markdown: editedMarkdown,
          active_seconds: activeSeconds,
        }),
      });
      setPendingAttempt(null);
      setFile(null);
      onGraded(graded);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Agent 1 grading failed");
    } finally {
      setBusy("idle");
      onStageChange?.("idle");
    }
  };

  return (
    <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-4 space-y-3 dark:border-slate-800 dark:bg-slate-800/40">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2 text-xs font-semibold text-slate-800 dark:text-slate-100">
          <Camera className="h-4 w-4 text-indigo-600 dark:text-indigo-400" />
          Two-Step Handwritten Photo / Diagram Submission
        </div>
        <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
          Step A: Transcribe (Hydrogen low) → Step B: Confirm &amp; Grade
        </span>
      </div>

      {!pendingAttempt ? (
        <div className="flex flex-wrap items-center gap-3">
          <label className="inline-flex items-center gap-2 rounded-lg border border-dashed border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:border-blue-400 cursor-pointer dark:border-slate-600 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-blue-500">
            <Upload className="h-3.5 w-3.5 text-slate-500 dark:text-slate-400" />
            <span>{file ? file.name : "Select .png / .jpg / .webp photo"}</span>
            <input
              type="file"
              accept=".png,.jpg,.jpeg,.webp"
              className="hidden"
              onChange={(e) => setFile(e.target.files?.[0] || null)}
            />
          </label>

          <button
            type="button"
            disabled={!file || busy !== "idle"}
            onClick={handleTranscribe}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-indigo-700 disabled:opacity-40"
          >
            {busy === "transcribing" ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Camera className="h-3.5 w-3.5" />}
            Step A: Transcribe &amp; Prepare Reference
          </button>
        </div>
      ) : (
        <div className="space-y-3 rounded-lg border border-indigo-200 bg-white p-3.5 dark:border-indigo-800 dark:bg-slate-900">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-semibold text-indigo-900 dark:text-indigo-200">
              Review &amp; Edit Transcription Before Agent 1 Grades
            </span>
            <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[11px] font-mono text-emerald-700 dark:bg-emerald-950/60 dark:border-emerald-800 dark:text-emerald-300">
              <CheckCircle2 className="h-3 w-3" /> Agent 2 Reference: READY (Isolated)
            </span>
          </div>

          {pendingAttempt.uploaded_image_url && (
            <img
              src={pendingAttempt.uploaded_image_url}
              alt="Uploaded handwritten work"
              className="max-h-56 rounded border border-slate-200 dark:border-slate-700 object-contain"
            />
          )}

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11px] font-semibold text-slate-600 dark:text-slate-400 mb-1">
                Editable Transcription (Markdown + LaTeX)
              </label>
              <textarea
                rows={7}
                value={editedMarkdown}
                onChange={(e) => setEditedMarkdown(e.target.value)}
                className="w-full rounded-lg border border-slate-300 p-2.5 font-mono text-xs text-slate-800 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block text-[11px] font-semibold text-slate-600 dark:text-slate-400 mb-1">
                Live KaTeX Preview
              </label>
              <div className="h-[162px] overflow-y-auto rounded-lg border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-700 dark:bg-slate-950">
                <MathRenderer content={editedMarkdown} />
              </div>
            </div>
          </div>

          <div className="flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={() => setPendingAttempt(null)}
              className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              Cancel
            </button>
            <button
              type="button"
              disabled={busy !== "idle"}
              onClick={handleConfirmAndGrade}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-emerald-700 disabled:opacity-40"
            >
              {busy === "grading" ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <CheckCircle2 className="h-3.5 w-3.5" />}
              Step B: Confirm &amp; Grade with Agent 1
            </button>
          </div>
        </div>
      )}

      {error && <p className="text-xs text-rose-600 font-medium">{error}</p>}
    </div>
  );
}
