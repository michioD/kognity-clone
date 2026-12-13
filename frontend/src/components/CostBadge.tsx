"use client";

import React from "react";
import Link from "next/link";
import { Coins, Zap } from "lucide-react";
import { useAppContext } from "@/lib/AppContext";

export function CostBadge() {
  const { usage } = useAppContext();
  const cost = usage ? usage.total_cost_usd : 0;
  const hitRate = usage ? Math.round(usage.cache_hit_rate * 100) : 0;

  return (
    <Link
      href="/analytics"
      className="inline-flex items-center gap-2 rounded-full border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:border-blue-300 hover:bg-blue-50/50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:border-blue-500 dark:hover:bg-slate-800/80 transition"
      title="View live API spend, cache-hit telemetry, and model router settings"
    >
      <span className="inline-flex items-center gap-1 font-mono font-semibold text-slate-900 dark:text-slate-100">
        <Coins className="h-3.5 w-3.5 text-amber-600 dark:text-amber-400" />
        ${cost.toFixed(4)}
      </span>
      <span className="text-slate-300 dark:text-slate-600">|</span>
      <span className="inline-flex items-center gap-1 text-emerald-700 dark:text-emerald-400 font-mono">
        <Zap className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
        {hitRate}% cache
      </span>
    </Link>
  );
}
