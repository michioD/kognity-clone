"use client";

import React from "react";

interface StrengthBarProps {
  masteryPct: number; // 0..100
  label?: string;
  compact?: boolean;
}

export function StrengthBar({ masteryPct, label, compact = false }: StrengthBarProps) {
  const pct = Math.round(Math.max(0, Math.min(100, masteryPct)));
  const isEmerald = pct >= 85;
  const isAmber = pct >= 65 && pct < 85;

  const barColor = isEmerald
    ? "bg-emerald-500"
    : isAmber
    ? "bg-amber-500"
    : "bg-red-500";

  const textColor = isEmerald
    ? "text-emerald-700 dark:text-emerald-400"
    : isAmber
    ? "text-amber-700 dark:text-amber-400"
    : "text-red-600 dark:text-red-400";

  const visualWidth = pct === 0 ? 4 : Math.max(8, pct);

  return (
    <div className="w-full space-y-1">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className={`font-medium ${textColor}`}>
          {label ? `${label} ` : ""}
          <span className="font-mono font-semibold">{pct}%</span>
        </span>
      </div>
      <div
        className={`${
          compact ? "h-1.5" : "h-2"
        } w-full overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800`}
      >
        <div
          className={`h-full rounded-full transition-all duration-300 ${barColor}`}
          style={{ width: `${visualWidth}%` }}
        />
      </div>
    </div>
  );
}
