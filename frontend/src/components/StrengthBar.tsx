"use client";

import React from "react";

interface StrengthBarProps {
  retrievability: number; // 0..1
  stabilityDays?: number;
  flaggedWeak?: boolean;
  compact?: boolean;
}

export function StrengthBar({
  retrievability,
  stabilityDays,
  flaggedWeak = false,
  compact = false,
}: StrengthBarProps) {
  const pct = Math.round(Math.max(0, Math.min(1, retrievability)) * 100);
  const isEmerald = pct >= 85;
  const isAmber = pct >= 65 && pct < 85;

  const barColor = isEmerald
    ? "bg-emerald-500"
    : isAmber
    ? "bg-amber-500"
    : "bg-red-500 pulse-crimson";

  const badgeStyle = isEmerald
    ? "bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800"
    : isAmber
    ? "bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800"
    : "bg-red-50 text-red-700 border-red-200 dark:bg-red-950/60 dark:text-red-300 dark:border-red-800";

  const visualWidth = pct === 0 ? 6 : Math.max(10, pct);

  return (
    <div className="w-full">
      <div className="flex items-center justify-between gap-2 mb-1">
        <div className="flex items-center gap-1.5">
          <span className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold ${badgeStyle}`}>
            R = {pct}%
          </span>
          {pct < 65 && (
            <span className="inline-flex items-center gap-1 text-[11px] font-medium text-red-600 dark:text-red-400">
              <span className="h-1.5 w-1.5 rounded-full bg-red-500 animate-ping" />
              Needs Practice
            </span>
          )}
          {flaggedWeak && (
            <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-rose-700 dark:bg-rose-950/80 dark:text-rose-300">
              Flagged Weak
            </span>
          )}
        </div>
        {!compact && stabilityDays !== undefined && (
          <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">S = {stabilityDays.toFixed(1)}d</span>
        )}
      </div>
      <div className="h-2.5 w-full overflow-hidden rounded-full bg-slate-100 border border-slate-200/80 dark:bg-slate-800 dark:border-slate-700">
        <div
          className={`h-full rounded-full transition-all duration-300 ${barColor}`}
          style={{ width: `${visualWidth}%` }}
        />
      </div>
    </div>
  );
}
