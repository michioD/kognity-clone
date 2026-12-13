"use client";

import React, { useState } from "react";
import { Award, CheckCircle2, ShieldCheck, X, Loader2 } from "lucide-react";
import { apiFetch, ConqueredDetailOut, ExerciseOut, TopicSummary } from "@/lib/api";
import { MathRenderer } from "./MathRenderer";
import { StrengthBar } from "./StrengthBar";

interface ConqueredGridProps {
  topics: TopicSummary[];
  conqueredExercises: ExerciseOut[];
}

export function ConqueredGrid({ topics, conqueredExercises }: ConqueredGridProps) {
  const [drawerData, setDrawerData] = useState<ConqueredDetailOut | null>(null);
  const [loadingId, setLoadingId] = useState<number | null>(null);

  const openConqueredTile = async (exerciseId: number) => {
    setLoadingId(exerciseId);
    try {
      const detail = await apiFetch<ConqueredDetailOut>(`/api/grading/conquered/${exerciseId}`);
      setDrawerData(detail);
    } catch {
      // ignore
    } finally {
      setLoadingId(null);
    }
  };

  return (
    <div className="space-y-4">
      {topics.map((topic) => {
        const topicConquered = conqueredExercises.filter((e) => e.topic_id === topic.id && e.conquered);
        const m5 = topic.mastery_counts["5m"] || { conquered: 0, total: 0 };
        const m10 = topic.mastery_counts["10m"] || { conquered: 0, total: 0 };
        const m20 = topic.mastery_counts["20+m"] || { conquered: 0, total: 0 };

        return (
          <div key={topic.id} className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
            <div className="flex flex-col md:flex-row md:items-center justify-between gap-3 mb-3">
              <div>
                <h3 className="text-sm font-bold text-slate-900 dark:text-slate-100">{topic.title}</h3>
                <p className="text-xs text-slate-500 dark:text-slate-400">{topic.description}</p>
              </div>
              <div className="w-full md:w-64">
                <StrengthBar
                  retrievability={topic.retrievability}
                  stabilityDays={topic.fsrs_stability}
                  flaggedWeak={topic.flagged_weak}
                />
              </div>
            </div>

            {/* Segmented Mastery Tiles */}
            <div className="grid grid-cols-3 gap-2 mb-3">
              <div className="rounded-lg border border-emerald-200 bg-emerald-50/60 px-3 py-2 dark:border-emerald-900 dark:bg-emerald-950/40">
                <div className="text-[11px] font-medium text-emerald-800 dark:text-emerald-300">Easy (5m)</div>
                <div className="text-base font-bold font-mono text-emerald-950 dark:text-emerald-100">
                  {m5.conquered}/{m5.total}
                </div>
              </div>
              <div className="rounded-lg border border-amber-200 bg-amber-50/60 px-3 py-2 dark:border-amber-900 dark:bg-amber-950/40">
                <div className="text-[11px] font-medium text-amber-800 dark:text-amber-300">Medium (10m)</div>
                <div className="text-base font-bold font-mono text-amber-950 dark:text-amber-100">
                  {m10.conquered}/{m10.total}
                </div>
              </div>
              <div className="rounded-lg border border-indigo-200 bg-indigo-50/60 px-3 py-2 dark:border-indigo-900 dark:bg-indigo-950/40">
                <div className="text-[11px] font-medium text-indigo-800 dark:text-indigo-300">Hard (20+m)</div>
                <div className="text-base font-bold font-mono text-indigo-950 dark:text-indigo-100">
                  {m20.conquered}/{m20.total}
                </div>
              </div>
            </div>

            {topicConquered.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {topicConquered.map((ex) => (
                  <button
                    key={ex.id}
                    type="button"
                    onClick={() => openConqueredTile(ex.id)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800 hover:border-emerald-400 hover:bg-emerald-50 dark:border-emerald-800 dark:bg-slate-800 dark:text-slate-100 dark:hover:bg-emerald-950/50 transition"
                  >
                    {loadingId === ex.id ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin text-emerald-600" />
                    ) : (
                      <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                    )}
                    <span className="truncate max-w-[220px]">{ex.title}</span>
                    <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600 dark:bg-slate-700 dark:text-slate-300">
                      {ex.difficulty_tier}
                    </span>
                  </button>
                ))}
              </div>
            ) : (
              <p className="text-xs text-slate-400 dark:text-slate-500 italic">No conquered exercises recorded yet for this topic.</p>
            )}
          </div>
        );
      })}

      {/* Permanent Conquered Detail Drawer */}
      {drawerData && (
        <div className="fixed inset-0 z-50 flex justify-end bg-slate-950/60 backdrop-blur-[1px]">
          <div className="h-full w-full max-w-2xl overflow-y-auto bg-white p-6 shadow-2xl space-y-5 dark:bg-slate-900 dark:border-l dark:border-slate-800">
            <div className="flex items-start justify-between border-b border-slate-200 pb-4 dark:border-slate-800">
              <div>
                <div className="flex items-center gap-2 mb-1">
                  <Award className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                  <span className="text-xs font-semibold uppercase tracking-wider text-emerald-700 dark:text-emerald-300">
                    Permanent Conquered Record
                  </span>
                </div>
                <h2 className="text-lg font-bold text-slate-900 dark:text-slate-100">{drawerData.exercise.title}</h2>
                <div className="mt-1 flex flex-wrap gap-2 text-xs font-mono text-slate-500 dark:text-slate-400">
                  <span>Tier: {drawerData.exercise.difficulty_tier}</span>
                  <span>·</span>
                  <span>Verdict: {drawerData.attempt.verdict}</span>
                  <span>·</span>
                  <span>Cost: ${drawerData.attempt.total_cost_usd.toFixed(5)}</span>
                </div>
              </div>
              <button
                type="button"
                onClick={() => setDrawerData(null)}
                className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <section className="rounded-xl border border-slate-200 bg-slate-50 p-4 dark:border-slate-800 dark:bg-slate-800/60">
              <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 mb-2">
                Exercise Problem Statement
              </h3>
              <MathRenderer content={drawerData.exercise.problem_markdown} />
            </section>

            <section className="rounded-xl border border-blue-200 bg-blue-50/40 p-4 space-y-2 dark:border-blue-900 dark:bg-blue-950/30">
              <h3 className="text-xs font-bold uppercase tracking-wider text-blue-700 dark:text-blue-300">
                Your Submitted Work ({drawerData.attempt.submission_mode})
              </h3>
              {drawerData.attempt.uploaded_image_url && (
                <img
                  src={drawerData.attempt.uploaded_image_url}
                  alt="Submitted work"
                  className="max-h-60 rounded border border-slate-200 dark:border-slate-700"
                />
              )}
              <MathRenderer
                content={drawerData.attempt.transcription_markdown || drawerData.attempt.user_answer_text}
              />
            </section>

            <section className="rounded-xl border border-emerald-200 bg-emerald-50/40 p-4 space-y-2 dark:border-emerald-900 dark:bg-emerald-950/30">
              <div className="flex items-center justify-between">
                <h3 className="text-xs font-bold uppercase tracking-wider text-emerald-800 dark:text-emerald-300">
                  Agent 1 Rubric Verdict ({Math.round(drawerData.attempt.score * 100)}%)
                </h3>
                <span className="font-mono text-[11px] text-emerald-700 dark:text-emerald-400">
                  Grader: {drawerData.attempt.grader_model}
                </span>
              </div>
              <MathRenderer content={drawerData.attempt.feedback_markdown} />
            </section>

            {drawerData.reference_solution && (
              <section className="rounded-xl border border-slate-200 bg-white p-4 space-y-2 dark:border-slate-800 dark:bg-slate-950">
                <div className="flex items-center justify-between">
                  <h3 className="text-xs font-bold uppercase tracking-wider text-slate-600 dark:text-slate-300 flex items-center gap-1.5">
                    <ShieldCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                    Agent 2 Blind Reference Solution
                  </h3>
                  <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
                    {drawerData.reference_solution.model_used} · SymPy:{" "}
                    {drawerData.reference_solution.sympy_verified ? "VERIFIED" : "UNVERIFIED"}
                  </span>
                </div>
                <MathRenderer content={drawerData.reference_solution.solution_markdown} />
              </section>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
