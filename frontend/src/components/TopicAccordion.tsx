"use client";

import React, { useState } from "react";
import Link from "next/link";
import { ChevronDown, ChevronRight, Clock, CheckCircle2, RefreshCw, Play } from "lucide-react";
import { TopicAccordionItem } from "@/lib/api";
import { StrengthBar } from "./StrengthBar";
import { MathRenderer } from "./MathRenderer";

interface TopicAccordionProps {
  courseId: number;
  topics: TopicAccordionItem[];
}

export function TopicAccordion({ courseId, topics }: TopicAccordionProps) {
  const [expandedTopics, setExpandedTopics] = useState<Record<number, boolean>>(() => {
    const init: Record<number, boolean> = {};
    if (topics.length > 0) init[topics[0].id] = true;
    return init;
  });

  const toggleTopic = (tid: number) => {
    setExpandedTopics((prev) => ({ ...prev, [tid]: !prev[tid] }));
  };

  return (
    <div className="space-y-3">
      {topics.map((topic) => {
        const isOpen = Boolean(expandedTopics[topic.id]);
        return (
          <div
            key={topic.id}
            className="rounded-2xl border border-slate-200 bg-white overflow-hidden shadow-xs dark:border-slate-800 dark:bg-slate-900"
          >
            {/* Topic Header (click to expand) */}
            <button
              type="button"
              onClick={() => toggleTopic(topic.id)}
              className="w-full flex flex-col md:flex-row md:items-center justify-between gap-3 px-5 py-4 text-left hover:bg-slate-50/70 dark:hover:bg-slate-800/50 transition"
            >
              <div className="flex items-start gap-2.5 min-w-0">
                {isOpen ? (
                  <ChevronDown className="h-5 w-5 text-blue-600 dark:text-blue-400 mt-0.5 shrink-0" />
                ) : (
                  <ChevronRight className="h-5 w-5 text-slate-400 mt-0.5 shrink-0" />
                )}
                <div>
                  <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">{topic.title}</h2>
                  <p className="text-xs text-slate-500 dark:text-slate-400">{topic.description}</p>
                </div>
              </div>

              <div className="flex items-center gap-4 shrink-0">
                <span className="inline-flex items-center gap-1 font-mono text-xs text-slate-500 dark:text-slate-400">
                  <Clock className="h-3.5 w-3.5" /> {topic.hours_spent.toFixed(1)} hrs spent
                </span>
                <div className="w-44">
                  <StrengthBar masteryPct={topic.mastery_pct} compact />
                </div>
              </div>
            </button>

            {/* Expanded Subtopics */}
            {isOpen && (
              <div className="border-t border-slate-100 bg-slate-50/50 p-4 space-y-4 dark:border-slate-800 dark:bg-slate-950/40">
                {topic.subtopics.map((sub) => (
                  <div
                    key={sub.id}
                    className="rounded-xl border border-slate-200 bg-white p-4 space-y-3 dark:border-slate-800 dark:bg-slate-900"
                  >
                    <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
                      <div>
                        <h3 className="text-sm font-bold text-slate-900 dark:text-slate-100">{sub.title}</h3>
                        {sub.formula_notes && (
                          <div className="mt-1 text-xs text-slate-600 dark:text-slate-300">
                            <MathRenderer content={sub.formula_notes} />
                          </div>
                        )}
                      </div>

                      <div className="flex flex-wrap items-center gap-3">
                        <span className="inline-flex items-center gap-1 rounded-md bg-slate-100 px-2 py-1 font-mono text-[11px] text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                          <Clock className="h-3 w-3" /> {sub.hours_spent.toFixed(2)} hrs spent
                        </span>
                        <span className="font-mono text-[11px] text-slate-600 dark:text-slate-300">
                          Easy {sub.easy_conquered}/{sub.easy_total} · Medium {sub.medium_conquered}/{sub.medium_total} · Hard {sub.hard_conquered}/{sub.hard_total}
                        </span>
                        <div className="w-44">
                          <StrengthBar masteryPct={sub.mastery_pct} label="Mastery" compact />
                        </div>
                      </div>
                    </div>

                    {/* Problems ordered strictly easiest -> medium -> hard */}
                    <div className="divide-y divide-slate-100 rounded-lg border border-slate-200 dark:divide-slate-800 dark:border-slate-800">
                      {sub.problems.length === 0 ? (
                        <div className="p-3 text-xs text-slate-400">No problems in this subtopic yet.</div>
                      ) : (
                        sub.problems.map((p) => {
                          const tierBadge =
                            p.difficulty_tier === "easy"
                              ? "bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800"
                              : p.difficulty_tier === "medium"
                              ? "bg-amber-50 text-amber-800 border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800"
                              : "bg-indigo-50 text-indigo-700 border-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-300 dark:border-indigo-800";

                          const tierLabel =
                            p.difficulty_tier.charAt(0).toUpperCase() + p.difficulty_tier.slice(1);

                          return (
                            <Link
                              key={p.id}
                              href={`/courses/${courseId}/problems/${p.id}`}
                              className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 hover:bg-blue-50/40 dark:hover:bg-slate-800/70 transition"
                            >
                              <div className="flex flex-wrap items-center gap-2 min-w-0">
                                {/* Decoupled conceptual difficulty + clock time badge */}
                                <span className={`rounded border px-2 py-0.5 font-mono text-[11px] font-bold ${tierBadge}`}>
                                  {tierLabel} · ~{p.estimated_minutes}m
                                </span>
                                {p.review_mode === "setup_only" && (
                                  <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                                    setup-only review
                                  </span>
                                )}
                                <span className="text-xs font-semibold text-slate-900 dark:text-slate-100 truncate max-w-md">
                                  {p.title}
                                </span>
                              </div>

                              <div className="flex items-center gap-2.5 text-xs shrink-0">
                                {p.status_label === "Due for Variant Reset" && (
                                  <span className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold text-amber-800 dark:bg-amber-950/70 dark:text-amber-300">
                                    <RefreshCw className="h-3 w-3" /> Due for Variant Reset
                                  </span>
                                )}
                                {p.status_label === "Conquered" && (
                                  <span className="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-semibold text-emerald-800 dark:bg-emerald-950/70 dark:text-emerald-300">
                                    <CheckCircle2 className="h-3 w-3" /> Conquered ({Math.round(p.earned_credit * 100)}%)
                                  </span>
                                )}
                                {p.status_label === "In Progress" && (
                                  <span className="rounded-full bg-blue-100 px-2 py-0.5 text-[11px] font-semibold text-blue-800 dark:bg-blue-950/70 dark:text-blue-300">
                                    In Progress
                                  </span>
                                )}
                                {p.status_label === "Unseen" && (
                                  <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-400">
                                    Unseen
                                  </span>
                                )}
                                <span className="inline-flex items-center gap-1 font-semibold text-blue-600 dark:text-blue-400">
                                  <Play className="h-3.5 w-3.5" /> Open
                                </span>
                              </div>
                            </Link>
                          );
                        })
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
