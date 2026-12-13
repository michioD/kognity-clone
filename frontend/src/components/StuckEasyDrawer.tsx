"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { LifeBuoy, Loader2, Sparkles, ArrowRight, CheckCircle2 } from "lucide-react";
import { apiFetch, RemediationItem } from "@/lib/api";

interface StuckEasyDrawerProps {
  courseId: number;
  problemId: number;
  failedKcIds: string[];
  highlighted: boolean;
}

export function StuckEasyDrawer({ courseId, problemId, failedKcIds, highlighted }: StuckEasyDrawerProps) {
  const [items, setItems] = useState<RemediationItem[]>([]);
  const [emptyBank, setEmptyBank] = useState(false);
  const [loading, setLoading] = useState(false);
  const [generating, setGenerating] = useState(false);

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
    loadRemediation();
  }, [loadRemediation]);

  const handleGenerateMicroDrills = async () => {
    setGenerating(true);
    try {
      await apiFetch(`/api/remediation/${problemId}/generate-micro-drills`, { method: "POST" });
      await loadRemediation();
    } finally {
      setGenerating(false);
    }
  };

  return (
    <section
      className={`rounded-2xl border p-4 space-y-3 transition ${
        highlighted
          ? "border-amber-400 bg-amber-50/70 dark:border-amber-600 dark:bg-amber-950/30"
          : "border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900"
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <LifeBuoy className={`h-4 w-4 ${highlighted ? "text-amber-600 dark:text-amber-400" : "text-blue-600 dark:text-blue-400"}`} />
          <h3 className="text-xs font-bold uppercase tracking-wider text-slate-800 dark:text-slate-100">
            Stuck? Practice Related Easy Problems
          </h3>
        </div>
        {failedKcIds.length > 0 && (
          <span className="rounded-full bg-rose-100 px-2 py-0.5 font-mono text-[10px] font-semibold text-rose-800 dark:bg-rose-950/70 dark:text-rose-300">
            Filtered to missed KC: {failedKcIds.join(", ")}
          </span>
        )}
      </div>

      {loading ? (
        <div className="flex items-center gap-2 text-xs text-slate-500">
          <Loader2 className="h-3.5 w-3.5 animate-spin" /> Querying Q-matrix...
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>No matching Easy problems found in bank yet.</span>
          <button
            type="button"
            onClick={handleGenerateMicroDrills}
            disabled={generating}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-indigo-700 disabled:opacity-40"
          >
            {generating ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
            Generate 2 Easy Warm-Ups
          </button>
        </div>
      ) : (
        <div className="space-y-2">
          {items.map((it) => (
            <Link
              key={it.problem_id}
              href={`/courses/${courseId}/problems/${it.problem_id}`}
              className="flex items-center justify-between gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs hover:border-blue-400 dark:border-slate-700 dark:bg-slate-800/80 dark:hover:border-blue-500 transition"
            >
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <span className="rounded bg-emerald-50 border border-emerald-200 px-1.5 py-0.5 font-mono text-[10px] font-bold text-emerald-700 dark:bg-emerald-950/60 dark:border-emerald-800 dark:text-emerald-300">
                    {it.difficulty_tier} · ~{it.estimated_minutes}m
                  </span>
                  {it.conquered && <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />}
                  <span className="font-semibold text-slate-900 dark:text-slate-100 truncate">{it.title}</span>
                </div>
                <p className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5 truncate">
                  Shared KCs: {it.shared_kcs.join(", ")}
                </p>
              </div>
              <ArrowRight className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400 shrink-0" />
            </Link>
          ))}
          {emptyBank && (
            <button
              type="button"
              onClick={handleGenerateMicroDrills}
              disabled={generating}
              className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-300 bg-indigo-50 px-3 py-1.5 text-xs font-semibold text-indigo-800 hover:bg-indigo-100 dark:border-indigo-800 dark:bg-indigo-950/50 dark:text-indigo-300"
            >
              {generating ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
              Generate Targeted Easy Drills
            </button>
          )}
        </div>
      )}
    </section>
  );
}
