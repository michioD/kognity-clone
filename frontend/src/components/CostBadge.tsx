"use client";

import Link from "next/link";
import { Coins, Zap } from "lucide-react";
import { useAppContext } from "@/lib/AppContext";

export function CostBadge() {
  const { usage } = useAppContext();
  if (!usage) return null;
  return (
    <Link href="/analytics" className="spend" title="API spend and cache hit rate">
      <Coins size={16} className="text-amber-500" />${usage.total_cost_usd.toFixed(4)}
      <span><Zap size={15} className="text-violet-500"/>{Math.round(usage.cache_hit_rate * 100)}% cache</span>
    </Link>
  );
}
