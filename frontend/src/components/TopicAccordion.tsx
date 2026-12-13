"use client";

import React, { useState } from "react";
import Link from "next/link";
import { ChevronDown, ChevronRight } from "lucide-react";
import { TopicAccordionItem } from "@/lib/api";
import { StrengthBar } from "./StrengthBar";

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
          <div key={topic.id} className="space-y-2">
            {/* Topic Row: [Topic (click to expand)]  |  [# hrs spent, mastery %] */}
            <button
              type="button"
              onClick={() => toggleTopic(topic.id)}
              className="w-full flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-slate-400 dark:hover:border-slate-600 px-4 py-3 text-left transition-colors"
            >
              <div className="flex items-center gap-2 min-w-0">
                {isOpen ? (
                  <ChevronDown className="h-4 w-4 text-slate-500 shrink-0" />
                ) : (
                  <ChevronRight className="h-4 w-4 text-slate-400 shrink-0" />
                )}
                <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                  {topic.title}
                </span>
                {!isOpen && (
                  <span className="text-xs text-slate-400 dark:text-slate-500 shrink-0">
                    (click to expand)
                  </span>
                )}
              </div>

              <div className="flex items-center gap-4 shrink-0">
                <span className="font-mono text-xs text-slate-500 dark:text-slate-400 whitespace-nowrap">
                  {topic.hours_spent.toFixed(1)} hrs spent
                </span>
                <div className="w-40">
                  <StrengthBar masteryPct={topic.mastery_pct} compact />
                </div>
              </div>
            </button>

            {/* Expanded Subtopics ONLY: clicking a subtopic enters the 3-column Practice Arena */}
            {isOpen && (
              <div className="pl-6 sm:pl-10 space-y-2">
                {topic.subtopics.map((sub) => {
                  const firstProblem = sub.problems[0];

                  if (!firstProblem) {
                    return (
                      <div
                        key={sub.id}
                        className="flex items-center justify-between gap-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-900/40 px-4 py-2.5 opacity-60"
                      >
                        <span className="text-sm font-medium text-slate-600 dark:text-slate-400">
                          {sub.title} <span className="text-xs">(no problems yet)</span>
                        </span>
                        <div className="w-40 shrink-0">
                          <StrengthBar masteryPct={sub.mastery_pct} compact />
                        </div>
                      </div>
                    );
                  }

                  return (
                    <Link
                      key={sub.id}
                      href={`/courses/${courseId}/problems/${firstProblem.id}`}
                      className="flex items-center justify-between gap-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-slate-400 dark:hover:border-slate-600 px-4 py-2.5 transition-colors"
                    >
                      <span className="text-sm font-medium text-slate-800 dark:text-slate-100 truncate">
                        {sub.title}
                      </span>

                      <div className="w-40 shrink-0">
                        <StrengthBar masteryPct={sub.mastery_pct} compact />
                      </div>
                    </Link>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
