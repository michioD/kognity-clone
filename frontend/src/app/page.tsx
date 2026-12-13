"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  ArrowRight,
  BookOpen,
  Flame,
  FolderSync,
  Loader2,
  Play,
  Sparkles,
  CheckCircle2,
  Cpu,
} from "lucide-react";
import { apiFetch, CourseSummary, ExerciseOut, TopicSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";

interface QueueItem {
  course_slug: string;
  course_code: string;
  course_title: string;
  topic: TopicSummary;
  recommended_exercise: ExerciseOut | null;
}

export default function DashboardPage() {
  const { simulateDays, refreshUsage } = useAppContext();
  const [courses, setCourses] = useState<CourseSummary[]>([]);
  const [queue, setQueue] = useState<QueueItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [syncMessage, setSyncMessage] = useState<string | null>(null);
  const [ocrStatus, setOcrStatus] = useState<{ available?: boolean; model?: string } | null>(null);

  const loadData = useCallback(async () => {
    try {
      const [cData, qData, ocr] = await Promise.all([
        apiFetch<CourseSummary[]>(`/api/courses?simulate_days=${simulateDays}`),
        apiFetch<{ queue: QueueItem[] }>(`/api/review/queue?simulate_days=${simulateDays}&limit=12`),
        apiFetch<{ available?: boolean; model?: string }>("/api/sync/ocr-health"),
      ]);
      setCourses(cData);
      setQueue(qData.queue);
      setOcrStatus(ocr);
    } catch {
      // ignore initial boot race
    } finally {
      setLoading(false);
    }
  }, [simulateDays]);

  useEffect(() => {
    loadData();
  }, [loadData]);

  const handleResync = async () => {
    setSyncing(true);
    setSyncMessage(null);
    try {
      const res = await apiFetch<{
        courses_synced: number;
        files_added: number;
        files_updated: number;
        crops_created: number;
        drills_seeded: number;
      }>("/api/sync/resync", { method: "POST" });
      setSyncMessage(
        `Synced ${res.courses_synced} courses (+${res.files_added} files, +${res.crops_created} PDF crops, +${res.drills_seeded} drills).`
      );
      await loadData();
      await refreshUsage();
    } catch (err) {
      setSyncMessage(err instanceof Error ? err.message : "Sync failed");
    } finally {
      setSyncing(false);
    }
  };

  return (
    <div className="space-y-6">
      {/* Top Hero Strip */}
      <section className="flex flex-col md:flex-row md:items-center justify-between gap-4 rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
        <div>
          <h1 className="text-xl font-extrabold tracking-tight text-slate-900 dark:text-slate-100">
            Active STEM Practice Dashboard
          </h1>
          <p className="mt-1 text-sm text-slate-600 dark:text-slate-400">
            Zero-token drills, local GLM-OCR PDF cropping, isolated Agent 2 → SymPy → Agent 1 grading, and FSRS-6 + FIRe memory decay.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200">
            <Cpu className={`h-3.5 w-3.5 ${ocrStatus?.available ? "text-emerald-600 dark:text-emerald-400" : "text-amber-500"}`} />
            <span>
              Local OCR ({ocrStatus?.model || "glm-ocr"}):{" "}
              <strong>{ocrStatus?.available ? "Online ($0)" : "Fallback Text"}</strong>
            </span>
          </div>
          <button
            type="button"
            onClick={handleResync}
            disabled={syncing}
            className="inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-3.5 py-2 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50 dark:bg-blue-600 dark:hover:bg-blue-700"
          >
            {syncing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FolderSync className="h-3.5 w-3.5" />}
            Resync course-dir/
          </button>
        </div>
      </section>

      {syncMessage && (
        <div className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-xs font-medium text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950/50 dark:text-emerald-300">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          {syncMessage}
        </div>
      )}

      {/* Pre-injected Course Cards */}
      <section>
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
            Pre-Injected Courses ({courses.length})
          </h2>
          {simulateDays > 0 && (
            <span className="rounded-full bg-indigo-50 border border-indigo-200 px-2.5 py-0.5 text-xs font-semibold text-indigo-700 dark:bg-indigo-950/60 dark:border-indigo-800 dark:text-indigo-300">
              Previewing +{simulateDays} days FSRS decay
            </span>
          )}
        </div>

        {loading ? (
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            {[1, 2, 3].map((n) => (
              <div key={n} className="h-44 rounded-xl border border-slate-200 bg-white animate-pulse dark:border-slate-800 dark:bg-slate-900" />
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            {courses.map((c) => (
              <Link
                key={c.id}
                href={`/courses/${c.slug}`}
                className="group flex flex-col justify-between rounded-xl border border-slate-200 bg-white p-4 shadow-xs hover:border-blue-400 hover:shadow-sm transition dark:border-slate-800 dark:bg-slate-900 dark:hover:border-blue-500"
              >
                <div>
                  <div className="flex items-center justify-between gap-2 mb-1.5">
                    <span className="rounded-md bg-blue-50 px-2 py-0.5 font-mono text-xs font-bold text-blue-700 dark:bg-blue-950/70 dark:text-blue-300">
                      {c.code}
                    </span>
                    <span className="text-xs font-mono text-slate-500 dark:text-slate-400">
                      {c.file_count} files · {c.exercise_count} exercises
                    </span>
                  </div>
                  <h3 className="text-base font-bold text-slate-900 group-hover:text-blue-700 transition dark:text-slate-100 dark:group-hover:text-blue-400">
                    {c.title}
                  </h3>
                  <p className="mt-1 text-xs text-slate-500 dark:text-slate-400 line-clamp-2">{c.description}</p>
                </div>

                <div className="mt-4 pt-3 border-t border-slate-100 dark:border-slate-800 space-y-2">
                  <StrengthBar retrievability={c.avg_retrievability} compact />
                  <div className="flex items-center justify-between text-xs font-semibold text-blue-600 dark:text-blue-400">
                    <span className="inline-flex items-center gap-1">
                      <BookOpen className="h-3.5 w-3.5" /> Open DAG &amp; PDF Snipper
                    </span>
                    <ArrowRight className="h-3.5 w-3.5 group-hover:translate-x-0.5 transition" />
                  </div>
                </div>
              </Link>
            ))}
          </div>
        )}
      </section>

      {/* Daily Practice Queue Ranked by Lowest Retrievability */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
        <div className="flex flex-wrap items-center justify-between gap-2 mb-4">
          <div className="flex items-center gap-2">
            <Flame className="h-4 w-4 text-red-500" />
            <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">
              Daily Practice Queue (Lowest Retrievability First)
            </h2>
          </div>
          <span className="text-xs text-slate-500 dark:text-slate-400">
            Conquering advanced topics propagates fractional FIRe credit down prerequisites
          </span>
        </div>

        <div className="divide-y divide-slate-100 dark:divide-slate-800">
          {queue.map((item) => (
            <div
              key={item.topic.id}
              className="flex flex-col md:flex-row md:items-center justify-between gap-4 py-3.5"
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] font-bold text-slate-700 dark:bg-slate-800 dark:text-slate-200">
                    {item.course_code}
                  </span>
                  <Link
                    href={`/courses/${item.course_slug}`}
                    className="text-sm font-bold text-slate-900 hover:text-blue-600 truncate dark:text-slate-100 dark:hover:text-blue-400"
                  >
                    {item.topic.title}
                  </Link>
                </div>
                {item.recommended_exercise ? (
                  <p className="mt-1 text-xs text-slate-500 dark:text-slate-400 truncate">
                    Next up: <span className="font-medium text-slate-700 dark:text-slate-200">{item.recommended_exercise.title}</span>{" "}
                    <span className="font-mono text-[11px] text-slate-400 dark:text-slate-500">
                      [{item.recommended_exercise.difficulty_tier} · {item.recommended_exercise.source_type}]
                    </span>
                  </p>
                ) : (
                  <p className="mt-1 text-xs text-slate-400 dark:text-slate-500">No exercises yet — snip a PDF or generate a $0 drill.</p>
                )}
              </div>

              <div className="w-full md:w-64">
                <StrengthBar
                  retrievability={item.topic.retrievability}
                  stabilityDays={item.topic.fsrs_stability}
                  flaggedWeak={item.topic.flagged_weak}
                />
              </div>

              <div className="shrink-0">
                {item.recommended_exercise ? (
                  <Link
                    href={`/practice/${item.recommended_exercise.id}`}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-blue-700"
                  >
                    <Play className="h-3.5 w-3.5" /> Practice
                  </Link>
                ) : (
                  <Link
                    href={`/courses/${item.course_slug}`}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                  >
                    <Sparkles className="h-3.5 w-3.5" /> Add Drills
                  </Link>
                )}
              </div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
