"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { ArrowRight, CheckCircle2, ChevronDown, ChevronRight, Loader2, Sparkles } from "lucide-react";
import { apiFetch, RemediationItem } from "@/lib/api";

interface StuckEasyDrawerProps {
  courseId: number;
  problemId: number;
  failedKcIds: string[];
  highlighted: boolean;
}

export function StuckEasyDrawer({ courseId, problemId, failedKcIds, highlighted }: StuckEasyDrawerProps) {
  const [open, setOpen] = useState(highlighted);
  const [items, setItems] = useState<RemediationItem[]>([]);
  const [emptyBank, setEmptyBank] = useState(false);
  const [loading, setLoading] = useState(false);
  const [generating, setGenerating] = useState(false);

  useEffect(() => {
    if (highlighted) setOpen(true);
  }, [highlighted]);

  const loadRemediation = useCallback(async () => {
    setLoading(true);
    try {
      const qs = failedKcIds.length > 0 ? `?failed_kc_ids=${encodeURIComponent(failedKcIds.join(","))}` : "";
      const res = await apiFetch<{ items: RemediationItem[]; empty_for_failed_kc: boolean }>(
        `/api/remediation/${problemId}${qs}`
      );
      setItems(res.items || []);
      setEmptyBank(Boolean(res.empty_for_failed_kc));
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [problemId, failedKcIds]);

  useEffect(() => {
    if (open) {
      loadRemediation();
    }
  }, [open, loadRemediation]);

  const handleGenerateMicroDrills = async () => {
    setGenerating(true);
    try {
      await apiFetch(`/api/remediation/${problemId}/generate-micro-drills`, { method: "POST" });
      await loadRemediation();
    } finally {
      setGenerating(false);
    }
  };

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="w-full flex items-center justify-between rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 px-3.5 py-2 text-xs font-medium text-slate-600 hover:text-slate-900 hover:border-slate-400 dark:text-slate-400 dark:hover:text-slate-100 dark:hover:border-slate-600 transition-colors"
      >
        <span className="inline-flex items-center gap-1.5">
          <ChevronRight className="h-3.5 w-3.5" />
          Stuck? Practice related easy problems
        </span>
      </button>
    );
  }

  return (
    <section
      className={`rounded-lg border p-3.5 space-y-2.5 transition ${
        highlighted
          ? "border-amber-300 bg-amber-50/50 dark:border-amber-700 dark:bg-amber-950/25"
          : "border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900"
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setOpen(false)}
          className="inline-flex items-center gap-1.5 text-xs font-semibold text-slate-800 dark:text-slate-200"
        >
          <ChevronDown className="h-3.5 w-3.5" />
          Stuck? Practice related easy problems
        </button>
        {failedKcIds.length > 0 && (
          <span className="rounded bg-rose-100 px-2 py-0.5 font-mono text-[10px] font-medium text-rose-800 dark:bg-rose-950/70 dark:text-rose-300">
            KC: {failedKcIds.join(", ")}
          </span>
        )}
      </div>

      {loading ? (
        <div className="flex items-center gap-2 text-xs text-slate-500">
          <Loader2 className="h-3.5 w-3.5 animate-spin" /> Loading related problems...
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>No matching easy problems in bank yet.</span>
          <button
            type="button"
            onClick={handleGenerateMicroDrills}
            disabled={generating}
            className="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-2.5 py-1 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-40 dark:bg-slate-100 dark:text-slate-900"
          >
            {generating ? <Loader2 className="h-3 w-3 animate-spin" /> : <Sparkles className="h-3 w-3" />}
            Generate 2 Easy Warm-Ups
          </button>
        </div>
      ) : (
        <div className="space-y-1.5">
          {items.map((it) => (
            <Link
              key={it.problem_id}
              href={`/courses/${courseId}/problems/${it.problem_id}`}
              className="flex items-center justify-between gap-2 rounded-md border border-slate-200 bg-white px-3 py-2 text-xs hover:border-slate-400 dark:border-slate-700 dark:bg-slate-900 dark:hover:border-slate-500 transition-colors"
            >
              <div className="flex items-center gap-2 min-w-0">
                {it.conquered && <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500 shrink-0" />}
                <span className="font-medium text-slate-800 dark:text-slate-100 truncate">{it.title}</span>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <span className="font-mono text-[11px] text-emerald-700 dark:text-emerald-400">
                  {it.difficulty_tier} · ~{it.estimated_minutes}m
                </span>
                <ArrowRight className="h-3.5 w-3.5 text-slate-400 shrink-0" />
              </div>
            </Link>
          ))}
          {emptyBank && (
            <button
              type="button"
              onClick={handleGenerateMicroDrills}
              disabled={generating}
              className="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              {generating ? <Loader2 className="h-3 w-3 animate-spin" /> : <Sparkles className="h-3 w-3" />}
              Generate Targeted Easy Drills
            </button>
          )}
        </div>
      )}
    </section>
  );
}
