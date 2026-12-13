"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  Plus,
  BookOpen,
  Clock,
  FileText,
  Cpu,
  ChevronRight,
  Sparkles,
  CheckCircle2,
  AlertCircle,
} from "lucide-react";
import { apiFetch, CourseSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";
import { CourseUploadModal } from "@/components/CourseUploadModal";

export default function CourseDashboardPage() {
  const { simulateDays, syncVersion, syncNotice } = useAppContext();
  const [courses, setCourses] = useState<CourseSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [ocrStatus, setOcrStatus] = useState<{ available?: boolean; model?: string } | null>(null);
  const [uploadModalOpen, setUploadModalOpen] = useState(false);

  const loadDashboard = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [courseList, ocr] = await Promise.all([
        apiFetch<CourseSummary[]>(`/api/courses?simulate_days=${simulateDays}`),
        apiFetch<{ available?: boolean; model?: string }>("/api/sync/ocr-health").catch(() => null),
      ]);
      setCourses(courseList);
      setOcrStatus(ocr);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Failed to load courses");
    } finally {
      setLoading(false);
    }
  }, [simulateDays]);

  useEffect(() => {
    loadDashboard();
  }, [loadDashboard, syncVersion]);

  const totalHours = courses.reduce((acc, c) => acc + (c.hours_spent || 0), 0);
  const totalProblems = courses.reduce((acc, c) => acc + (c.problem_count || 0), 0);
  const totalConquered = courses.reduce(
    (acc, c) => acc + c.easy_conquered + c.medium_conquered + c.hard_conquered,
    0
  );

  return (
    <div className="space-y-6">
      {/* Header Row */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-slate-900 dark:text-slate-100">
            Course Dashboard
          </h1>
          <p className="text-sm text-slate-600 dark:text-slate-400 mt-1">
            FSRS-6 hierarchical mastery with strict conceptual difficulty &amp; blind two-agent verification.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          {ocrStatus && (
            <div
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border ${
                ocrStatus.available
                  ? "bg-emerald-50 dark:bg-emerald-950/50 border-emerald-200 dark:border-emerald-800 text-emerald-700 dark:text-emerald-300"
                  : "bg-slate-100 dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400"
              }`}
              title="Local zero-cost OCR worker status"
            >
              <Cpu className="w-3.5 h-3.5" />
              <span>
                OCR: {ocrStatus.model || "glm-ocr"} ({ocrStatus.available ? "Ready" : "Offline"})
              </span>
            </div>
          )}

          <button
            type="button"
            onClick={() => setUploadModalOpen(true)}
            className="inline-flex items-center gap-2 px-4 py-2 rounded-lg text-sm font-semibold bg-emerald-600 hover:bg-emerald-700 text-white shadow-sm transition-colors"
          >
            <Plus className="w-4 h-4" />
            Add a course (+)
          </button>
        </div>
      </div>

      {/* Sync / Decay notices */}
      {syncNotice && (
        <div className="flex items-center gap-2 px-4 py-2.5 rounded-lg bg-indigo-50 dark:bg-indigo-950/60 border border-indigo-200 dark:border-indigo-800 text-sm text-indigo-800 dark:text-indigo-200">
          <CheckCircle2 className="w-4 h-4 shrink-0 text-indigo-600 dark:text-indigo-400" />
          <span>{syncNotice}</span>
        </div>
      )}

      {simulateDays > 0 && (
        <div className="flex items-center gap-2 px-4 py-2 rounded-lg bg-amber-50 dark:bg-amber-950/50 border border-amber-200 dark:border-amber-800 text-xs font-medium text-amber-800 dark:text-amber-200">
          <Sparkles className="w-4 h-4 shrink-0" />
          <span>
            Simulating +{simulateDays} day{simulateDays === 1 ? "" : "s"} of FSRS-6 memory decay. Conquered problem records remain preserved.
          </span>
        </div>
      )}

      {/* Summary Strip */}
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-4">
          <div className="text-xs font-medium text-slate-500 dark:text-slate-400">Enrolled Courses</div>
          <div className="text-2xl font-bold text-slate-900 dark:text-slate-100 mt-1">
            {courses.length}
          </div>
        </div>
        <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-4">
          <div className="text-xs font-medium text-slate-500 dark:text-slate-400">Problems Conquered</div>
          <div className="text-2xl font-bold text-slate-900 dark:text-slate-100 mt-1">
            {totalConquered}{" "}
            <span className="text-sm font-normal text-slate-500 dark:text-slate-400">
              / {totalProblems}
            </span>
          </div>
        </div>
        <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-4">
          <div className="text-xs font-medium text-slate-500 dark:text-slate-400">Active Study Time</div>
          <div className="text-2xl font-bold text-slate-900 dark:text-slate-100 mt-1">
            {totalHours.toFixed(1)} hrs
          </div>
        </div>
      </div>

      {error && (
        <div className="flex items-center gap-2 p-4 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
          <AlertCircle className="w-4 h-4 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {/* Vertical Course List */}
      {loading && courses.length === 0 ? (
        <div className="space-y-3">
          {[1, 2, 3, 4].map((i) => (
            <div
              key={i}
              className="h-28 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 animate-pulse"
            />
          ))}
        </div>
      ) : (
        <div className="space-y-3">
          {courses.map((course) => (
            <Link
              key={course.id}
              href={`/courses/${course.id}`}
              className="group block rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-emerald-400 dark:hover:border-emerald-600 p-5 shadow-xs transition-all"
            >
              <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
                <div className="min-w-0 flex-1 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 text-xs font-mono font-semibold">
                      {course.code}
                    </span>
                    <h2 className="text-lg font-bold text-slate-900 dark:text-slate-100 group-hover:text-emerald-700 dark:group-hover:text-emerald-400 transition-colors truncate">
                      {course.title}
                    </h2>
                  </div>

                  {course.description && (
                    <p className="text-xs text-slate-600 dark:text-slate-400 line-clamp-1">
                      {course.description}
                    </p>
                  )}

                  <div className="flex flex-wrap items-center gap-4 pt-1 text-xs text-slate-500 dark:text-slate-400">
                    <span className="inline-flex items-center gap-1">
                      <BookOpen className="w-3.5 h-3.5" />
                      {course.problem_count} problems
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <FileText className="w-3.5 h-3.5" />
                      {course.file_count} files
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Clock className="w-3.5 h-3.5" />
                      {course.hours_spent.toFixed(1)} hrs spent
                    </span>
                    <span className="font-medium text-slate-700 dark:text-slate-300">
                      Easy {course.easy_conquered}/{course.easy_total} · Medium{" "}
                      {course.medium_conquered}/{course.medium_total} · Hard{" "}
                      {course.hard_conquered}/{course.hard_total}
                    </span>
                  </div>
                </div>

                {/* Live Decaying Mastery Bar */}
                <div className="flex items-center gap-4 lg:w-80 shrink-0">
                  <div className="flex-1">
                    <StrengthBar
                      masteryPct={course.mastery_pct}
                      label="Course Mastery"
                    />
                  </div>
                  <ChevronRight className="w-5 h-5 text-slate-400 group-hover:text-emerald-600 dark:group-hover:text-emerald-400 transition-colors shrink-0" />
                </div>
              </div>
            </Link>
          ))}

          {/* Add a course (+) bottom card */}
          <button
            type="button"
            onClick={() => setUploadModalOpen(true)}
            className="w-full rounded-xl border-2 border-dashed border-slate-300 dark:border-slate-700 hover:border-emerald-500 dark:hover:border-emerald-500 bg-slate-50/70 dark:bg-slate-900/40 hover:bg-emerald-50/40 dark:hover:bg-emerald-950/20 p-5 flex items-center justify-center gap-2 text-sm font-semibold text-slate-600 dark:text-slate-300 hover:text-emerald-700 dark:hover:text-emerald-300 transition-colors"
          >
            <Plus className="w-4 h-4" />
            Add a course (+) — upload .zip, .pdf, .mp4, .mp3, slides, or notes
          </button>
        </div>
      )}

      <CourseUploadModal
        open={uploadModalOpen}
        onClose={() => setUploadModalOpen(false)}
        onCompleted={() => loadDashboard()}
      />
    </div>
  );
}
