"use client";

import React, { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Crop, Loader2, Sparkles, CheckCircle2 } from "lucide-react";
import { apiFetch, CourseFileOut, ExerciseOut, TopicSummary } from "@/lib/api";

interface PdfSnipperProps {
  file: CourseFileOut;
  topics: TopicSummary[];
  onCropCreated?: (ex: ExerciseOut) => void;
}

export function PdfSnipper({ file, topics, onCropCreated }: PdfSnipperProps) {
  const [page, setPage] = useState(1);
  const [topicId, setTopicId] = useState<number>(topics[0]?.id ?? 0);
  const [title, setTitle] = useState("");
  const [saving, setSaving] = useState(false);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [imgLoaded, setImgLoaded] = useState(false);

  const imgRef = useRef<HTMLImageElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [dragStart, setDragStart] = useState<{ x: number; y: number } | null>(null);
  const [box, setBox] = useState<{ x0: number; y0: number; x1: number; y1: number } | null>(null);

  useEffect(() => {
    setPage(1);
    setBox(null);
    setStatusMsg(null);
  }, [file.id]);

  useEffect(() => {
    if (topics.length > 0 && !topics.some((t) => t.id === topicId)) {
      setTopicId(topics[0].id);
    }
  }, [topics, topicId]);

  const drawOverlay = (currentBox: { x0: number; y0: number; x1: number; y1: number } | null) => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    if (!currentBox) return;

    const x = Math.min(currentBox.x0, currentBox.x1) * canvas.width;
    const y = Math.min(currentBox.y0, currentBox.y1) * canvas.height;
    const w = Math.abs(currentBox.x1 - currentBox.x0) * canvas.width;
    const h = Math.abs(currentBox.y1 - currentBox.y0) * canvas.height;

    ctx.fillStyle = "rgba(37, 99, 235, 0.14)";
    ctx.fillRect(x, y, w, h);
    ctx.strokeStyle = "#2563eb";
    ctx.lineWidth = 2;
    ctx.setLineDash([6, 4]);
    ctx.strokeRect(x, y, w, h);
  };

  const syncCanvasSize = () => {
    const img = imgRef.current;
    const canvas = canvasRef.current;
    if (!img || !canvas) return;
    canvas.width = img.clientWidth;
    canvas.height = img.clientHeight;
    drawOverlay(box);
  };

  useEffect(() => {
    drawOverlay(box);
  }, [box]);

  const getNormPos = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    return {
      x: Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width)),
      y: Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height)),
    };
  };

  const handleMouseDown = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const pos = getNormPos(e);
    setDragStart(pos);
    setBox({ x0: pos.x, y0: pos.y, x1: pos.x, y1: pos.y });
    setStatusMsg(null);
  };

  const handleMouseMove = (e: React.MouseEvent<HTMLCanvasElement>) => {
    if (!dragStart) return;
    const pos = getNormPos(e);
    setBox({ x0: dragStart.x, y0: dragStart.y, x1: pos.x, y1: pos.y });
  };

  const handleMouseUp = () => {
    setDragStart(null);
  };

  const handleSaveCrop = async () => {
    if (!box) return;
    setSaving(true);
    setStatusMsg(null);
    try {
      const created = await apiFetch<ExerciseOut>("/api/crops/manual", {
        method: "POST",
        body: JSON.stringify({
          file_id: file.id,
          page_number: page,
          x0: Math.min(box.x0, box.x1),
          y0: Math.min(box.y0, box.y1),
          x1: Math.max(box.x0, box.x1),
          y1: Math.max(box.y0, box.y1),
          topic_id: topicId || null,
          title: title || null,
          run_ocr_now: true,
        }),
      });
      setStatusMsg(`Saved "${created.title}" (${created.difficulty_tier}, OCR: ${created.ocr_status})`);
      setTitle("");
      setBox(null);
      onCropCreated?.(created);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to save crop");
    } finally {
      setSaving(false);
    }
  };

  const totalPages = Math.max(1, file.page_count || 1);

  return (
    <div className="rounded-xl border border-slate-200 bg-white overflow-hidden dark:border-slate-800 dark:bg-slate-900">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-slate-50 px-3 py-2.5 dark:border-slate-800 dark:bg-slate-800/80">
        <div className="flex items-center gap-2">
          <Crop className="h-4 w-4 text-blue-600 dark:text-blue-400" />
          <span className="text-xs font-semibold text-slate-800 dark:text-slate-100 truncate max-w-[260px]" title={file.relative_path}>
            {file.relative_path}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setPage((p) => Math.max(1, p - 1));
              setBox(null);
              setImgLoaded(false);
            }}
            disabled={page <= 1}
            className="rounded-md border border-slate-200 bg-white p-1 text-slate-600 hover:bg-slate-100 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            <ChevronLeft className="h-4 w-4" />
          </button>
          <span className="text-xs font-mono text-slate-700 dark:text-slate-300">
            Page {page} / {totalPages}
          </span>
          <button
            type="button"
            onClick={() => {
              setPage((p) => Math.min(totalPages, p + 1));
              setBox(null);
              setImgLoaded(false);
            }}
            disabled={page >= totalPages}
            className="rounded-md border border-slate-200 bg-white p-1 text-slate-600 hover:bg-slate-100 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            <ChevronRight className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Controls Bar for Two-Click Snip Assignment */}
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 bg-white px-3 py-2 text-xs dark:border-slate-800 dark:bg-slate-900">
        <span className="text-slate-500 dark:text-slate-400">Drag on page to box any problem:</span>
        <select
          value={topicId}
          onChange={(e) => setTopicId(Number(e.target.value))}
          className="rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-xs text-slate-800 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
        >
          {topics.map((t) => (
            <option key={t.id} value={t.id}>
              {t.title}
            </option>
          ))}
        </select>
        <input
          type="text"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="Optional exercise title..."
          className="rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-800 flex-1 min-w-[150px] dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100 dark:placeholder:text-slate-500"
        />
        <button
          type="button"
          onClick={handleSaveCrop}
          disabled={!box || saving}
          className="inline-flex items-center gap-1.5 rounded-md bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-blue-700 disabled:opacity-40"
        >
          {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
          Snip &amp; OCR ($0)
        </button>
      </div>

      {statusMsg && (
        <div className="flex items-center gap-1.5 border-b border-emerald-100 bg-emerald-50 px-3 py-1.5 text-xs text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950/60 dark:text-emerald-300">
          <CheckCircle2 className="h-3.5 w-3.5" />
          {statusMsg}
        </div>
      )}

      {/* Interactive PDF Page Image + Canvas Overlay */}
      <div className="relative bg-slate-100 p-3 flex justify-center overflow-auto max-h-[680px] dark:bg-slate-950">
        <div className="relative inline-block shadow-sm border border-slate-300 bg-white select-none">
          {!imgLoaded && (
            <div className="flex items-center justify-center h-96 w-72 text-xs text-slate-500">
              <Loader2 className="h-4 w-4 animate-spin mr-2" /> Rendering page {page}...
            </div>
          )}
          <img
            ref={imgRef}
            src={`/api/courses/files/${file.id}/page/${page}?dpi=150`}
            alt={`${file.relative_path} page ${page}`}
            onLoad={() => {
              setImgLoaded(true);
              setTimeout(syncCanvasSize, 20);
            }}
            className={`max-w-full h-auto block ${imgLoaded ? "" : "hidden"}`}
            draggable={false}
          />
          <canvas
            ref={canvasRef}
            onMouseDown={handleMouseDown}
            onMouseMove={handleMouseMove}
            onMouseUp={handleMouseUp}
            className="absolute inset-0 cursor-crosshair"
          />
        </div>
      </div>
    </div>
  );
}
