"use client";

import React, { useEffect, useState } from "react";
import { Award, Loader2 } from "lucide-react";
import { apiFetch, CourseDetail, CourseSummary, ExerciseOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { ConqueredGrid } from "@/components/ConqueredGrid";

export default function ConqueredLedgerPage() {
  const { simulateDays } = useAppContext();
  const [courses, setCourses] = useState<CourseSummary[]>([]);
  const [selectedSlug, setSelectedSlug] = useState<string>("el2805");
  const [courseDetail, setCourseDetail] = useState<CourseDetail | null>(null);
  const [conquered, setConquered] = useState<ExerciseOut[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    apiFetch<CourseSummary[]>(`/api/courses?simulate_days=${simulateDays}`).then((list) => {
      setCourses(list);
      if (list.length > 0 && !list.some((c) => c.slug === selectedSlug)) {
        setSelectedSlug(list[0].slug);
      }
    });
  }, [simulateDays, selectedSlug]);

  useEffect(() => {
    if (!selectedSlug) return;
    setLoading(true);
    apiFetch<CourseDetail>(`/api/courses/${selectedSlug}?simulate_days=${simulateDays}`)
      .then(async (detail) => {
        setCourseDetail(detail);
        const ex = await apiFetch<ExerciseOut[]>(
          `/api/exercises?course_id=${detail.id}&conquered_only=true`
        );
        setConquered(ex);
      })
      .finally(() => setLoading(false));
  }, [selectedSlug, simulateDays]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200 bg-white p-5 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex items-center gap-2.5">
          <Award className="h-6 w-6 text-emerald-600 dark:text-emerald-400" />
          <div>
            <h1 className="text-xl font-extrabold text-slate-900 dark:text-slate-100">Permanent Conquered Ledger</h1>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Solved history is never erased when FSRS bars decay. Click any conquered tile to inspect your work, Agent 2&apos;s SymPy-verified solution, Agent 1&apos;s verdict, and API cost.
            </p>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {courses.map((c) => (
            <button
              key={c.slug}
              type="button"
              onClick={() => setSelectedSlug(c.slug)}
              className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                selectedSlug === c.slug
                  ? "bg-slate-900 text-white dark:bg-blue-600"
                  : "border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
              }`}
            >
              {c.code}
            </button>
          ))}
        </div>
      </div>

      {loading || !courseDetail ? (
        <div className="flex items-center justify-center py-16 text-sm text-slate-500 dark:text-slate-400">
          <Loader2 className="h-5 w-5 animate-spin mr-2" /> Loading permanent conquered records...
        </div>
      ) : (
        <ConqueredGrid topics={courseDetail.topics} conqueredExercises={conquered} />
      )}
    </div>
  );
}
