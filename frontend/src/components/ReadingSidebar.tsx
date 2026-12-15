"use client";

import React, { useState } from "react";
import { X } from "lucide-react";
import { AssignedReadingOut, KeyWordKC } from "@/lib/api";

interface ReadingSidebarProps {
  keyWords: KeyWordKC[];
  assignedReadings: AssignedReadingOut[];
  selected?: string | null;
  onFilterKc?: (kcSlug: string) => void;
}

export function ReadingSidebar({ keyWords, assignedReadings, onFilterKc, selected }: ReadingSidebarProps) {
  const [activeReader, setActiveReader] = useState<AssignedReadingOut | null>(null);

  return (
    <aside>
      <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-4 space-y-4">
        {/* Key Words in this problem */}
        <div className="space-y-2">
          <h2 className="text-xs font-semibold text-slate-800 dark:text-slate-200">
            Key Words in this problem:
          </h2>
          {keyWords.length === 0 ? (
            <p className="text-xs text-slate-400 dark:text-slate-500">None tagged yet.</p>
          ) : (
            <ul className="space-y-1">
              {keyWords.map((kc) => {
                const pct = Math.round(kc.mastery_score * 100);
                return (
                  <li key={kc.kc_id}>
                    <button
                      type="button"
                      aria-pressed={selected === kc.slug}
                      onClick={() => onFilterKc?.(kc.slug)}
                      className="w-full flex items-center justify-between gap-2 rounded px-1.5 py-1 text-left text-xs text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800 transition-colors"
                      title="Click to filter related easy problems for this concept"
                    >
                      <span className="truncate">• {kc.name}</span>
                      <span className="font-mono text-[11px] text-slate-400 dark:text-slate-500 shrink-0">
                        {pct}%
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        {/* Assigned reading to understand this problem */}
        <div className="border-t border-slate-100 dark:border-slate-800 pt-3 space-y-2">
          <h2 className="text-xs font-semibold text-slate-800 dark:text-slate-200">
            Assigned reading to understand this problem:
          </h2>
          {assignedReadings.length === 0 ? (
            <p className="text-xs text-slate-400 dark:text-slate-500">
              No reading slices linked yet.
            </p>
          ) : (
            <ul className="space-y-1">
              {assignedReadings.map((rd) => (
                <li key={rd.id}>
                  <button
                    type="button"
                    onClick={() => setActiveReader(rd)}
                    className="w-full rounded px-1.5 py-1 text-left text-xs text-blue-600 hover:bg-slate-100 hover:underline dark:text-blue-400 dark:hover:bg-slate-800 transition-colors truncate"
                  >
                    • {rd.label}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>

      {/* Inline Dynamic PDF Slice / Media Reader Modal */}
      {activeReader && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/70 p-4 backdrop-blur-[1px]">
          <div className="flex h-[88vh] w-full max-w-5xl flex-col rounded-xl border border-slate-200 bg-white shadow-2xl overflow-hidden dark:border-slate-800 dark:bg-slate-900">
            <div className="flex items-center justify-between border-b border-slate-200 px-4 py-3 dark:border-slate-800">
              <div>
                <h3 className="text-sm font-bold text-slate-900 dark:text-slate-100">
                  {activeReader.label}
                </h3>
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
                    className="max-h-full max-w-full rounded-lg border border-slate-300 dark:border-slate-700"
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
