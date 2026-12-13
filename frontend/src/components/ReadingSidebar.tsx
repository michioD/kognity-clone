"use client";

import React, { useState } from "react";
import { BookOpen, Film, FileText, Tag, X } from "lucide-react";
import { AssignedReadingOut, KeyWordKC } from "@/lib/api";

interface ReadingSidebarProps {
  keyWords: KeyWordKC[];
  assignedReadings: AssignedReadingOut[];
  onFilterKc?: (kcSlug: string) => void;
}

export function ReadingSidebar({ keyWords, assignedReadings, onFilterKc }: ReadingSidebarProps) {
  const [activeReader, setActiveReader] = useState<AssignedReadingOut | null>(null);

  return (
    <aside className="space-y-4">
      {/* Key Words in this problem */}
      <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900">
        <h2 className="flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-slate-600 dark:text-slate-300 mb-3">
          <Tag className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400" />
          Key Words in this problem:
        </h2>
        {keyWords.length === 0 ? (
          <p className="text-xs text-slate-400 dark:text-slate-500">No Knowledge Components tagged yet.</p>
        ) : (
          <ul className="space-y-2">
            {keyWords.map((kc) => {
              const pct = Math.round(kc.mastery_score * 100);
              return (
                <li key={kc.kc_id}>
                  <button
                    type="button"
                    onClick={() => onFilterKc?.(kc.slug)}
                    className="w-full text-left flex items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs hover:border-blue-400 hover:bg-blue-50/50 dark:border-slate-800 dark:bg-slate-800/70 dark:hover:border-blue-500 transition"
                    title="Click to filter related Easy remediation problems for this concept"
                  >
                    <span className="font-semibold text-slate-800 dark:text-slate-100">• {kc.name}</span>
                    <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">{pct}%</span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      {/* Assigned reading to understand this problem */}
      <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-xs dark:border-slate-800 dark:bg-slate-900">
        <h2 className="flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-slate-600 dark:text-slate-300 mb-3">
          <BookOpen className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
          Assigned reading to understand this problem:
        </h2>
        {assignedReadings.length === 0 ? (
          <p className="text-xs text-slate-400 dark:text-slate-500">
            No course textbook slices linked yet. Add PDFs or media in Course View.
          </p>
        ) : (
          <ul className="space-y-2">
            {assignedReadings.map((rd) => (
              <li key={rd.id}>
                <button
                  type="button"
                  onClick={() => setActiveReader(rd)}
                  className="w-full text-left flex items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-xs font-medium text-blue-700 hover:border-blue-400 hover:bg-blue-50/60 dark:border-slate-800 dark:bg-slate-800/70 dark:text-blue-300 dark:hover:border-blue-500 transition"
                >
                  {rd.reading_type === "media" ? (
                    <Film className="h-3.5 w-3.5 shrink-0" />
                  ) : (
                    <FileText className="h-3.5 w-3.5 shrink-0" />
                  )}
                  <span className="truncate">{rd.label}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Inline Dynamic PDF Slice / Media Reader Modal */}
      {activeReader && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/70 p-4 backdrop-blur-[1px]">
          <div className="flex h-[88vh] w-full max-w-5xl flex-col rounded-2xl border border-slate-200 bg-white shadow-2xl overflow-hidden dark:border-slate-800 dark:bg-slate-900">
            <div className="flex items-center justify-between border-b border-slate-200 px-4 py-3 dark:border-slate-800">
              <div>
                <h3 className="text-sm font-bold text-slate-900 dark:text-slate-100">{activeReader.label}</h3>
                <p className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                  {activeReader.source_file}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setActiveReader(null)}
                className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
              >
                <X className="h-5 w-5" />
              </button>
            </div>
            <div className="flex-1 bg-slate-100 dark:bg-slate-950">
              {activeReader.reading_type === "media" ? (
                <div className="flex h-full items-center justify-center p-6">
                  <video
                    controls
                    src={`${activeReader.url}#t=${Math.floor(activeReader.start_sec || 0)}`}
                    className="max-h-full max-w-full rounded-xl border border-slate-300 dark:border-slate-700"
                  />
                </div>
              ) : (
                <iframe
                  src={activeReader.url}
                  title={activeReader.label}
                  className="h-full w-full border-0"
                />
              )}
            </div>
          </div>
        </div>
      )}
    </aside>
  );
}
