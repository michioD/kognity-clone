"use client";

import React, { useMemo } from "react";
import { TopicSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";

interface PrereqGraphProps {
  topics: TopicSummary[];
  selectedTopicId: number | null;
  onSelectTopic: (topic: TopicSummary) => void;
}

export function PrereqGraph({ topics, selectedTopicId, onSelectTopic }: PrereqGraphProps) {
  const { theme } = useAppContext();
  const isDark = theme === "dark";

  const layout = useMemo(() => {
    const bySlug = new Map(topics.map((t) => [t.slug, t]));
    const depthMap = new Map<string, number>();

    const getDepth = (slug: string, stack = new Set<string>()): number => {
      if (depthMap.has(slug)) return depthMap.get(slug)!;
      if (stack.has(slug)) return 0;
      stack.add(slug);
      const t = bySlug.get(slug);
      if (!t || t.prereq_slugs.length === 0) {
        depthMap.set(slug, 0);
        return 0;
      }
      const d = 1 + Math.max(...t.prereq_slugs.map((p) => (bySlug.has(p) ? getDepth(p, stack) : 0)));
      depthMap.set(slug, d);
      return d;
    };

    topics.forEach((t) => getDepth(t.slug));

    const columns = new Map<number, TopicSummary[]>();
    topics.forEach((t) => {
      const col = depthMap.get(t.slug) ?? 0;
      const list = columns.get(col) ?? [];
      list.push(t);
      columns.set(col, list);
    });

    const colWidth = 225;
    const rowHeight = 104;
    const nodeW = 188;
    const nodeH = 68;
    const padX = 24;
    const padY = 24;

    const coords = new Map<string, { x: number; y: number; topic: TopicSummary }>();
    let maxRows = 1;
    const maxCol = Math.max(0, ...Array.from(columns.keys()));

    columns.forEach((colTopics, colIdx) => {
      maxRows = Math.max(maxRows, colTopics.length);
      colTopics.forEach((t, rowIdx) => {
        coords.set(t.slug, {
          x: padX + colIdx * colWidth,
          y: padY + rowIdx * rowHeight,
          topic: t,
        });
      });
    });

    const edges: Array<{ from: string; to: string; x1: number; y1: number; x2: number; y2: number }> = [];
    topics.forEach((t) => {
      const toPos = coords.get(t.slug);
      if (!toPos) return;
      t.prereq_slugs.forEach((pslug) => {
        const fromPos = coords.get(pslug);
        if (!fromPos) return;
        edges.push({
          from: pslug,
          to: t.slug,
          x1: fromPos.x + nodeW,
          y1: fromPos.y + nodeH / 2,
          x2: toPos.x,
          y2: toPos.y + nodeH / 2,
        });
      });
    });

    return {
      coords,
      edges,
      nodeW,
      nodeH,
      width: Math.max(640, padX * 2 + (maxCol + 1) * colWidth),
      height: Math.max(150, padY * 2 + maxRows * rowHeight - 20),
    };
  }, [topics]);

  return (
    <div className="w-full overflow-x-auto rounded-xl border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
      <div className="flex items-center justify-between mb-2 px-1">
        <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
          Interactive Prerequisite DAG (FIRe Credit Propagation)
        </span>
        <div className="flex items-center gap-3 text-[11px] text-slate-500 dark:text-slate-400">
          <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-emerald-500" /> ≥85%</span>
          <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-amber-500" /> 65–84%</span>
          <span className="inline-flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-red-500" /> &lt;65%</span>
        </div>
      </div>

      <svg width={layout.width} height={layout.height} className="block">
        <defs>
          <marker id="dag-arrow" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
            <path d="M 0 1 L 7 4 L 0 7 z" fill={isDark ? "#64748b" : "#94a3b8"} />
          </marker>
        </defs>

        {layout.edges.map((e) => {
          const midX = (e.x1 + e.x2) / 2;
          return (
            <path
              key={`${e.from}->${e.to}`}
              d={`M ${e.x1} ${e.y1} C ${midX} ${e.y1}, ${midX} ${e.y2}, ${e.x2 - 3} ${e.y2}`}
              fill="none"
              stroke={isDark ? "#475569" : "#cbd5e1"}
              strokeWidth={2}
              markerEnd="url(#dag-arrow)"
            />
          );
        })}

        {Array.from(layout.coords.values()).map(({ x, y, topic }) => {
          const pct = Math.round(topic.retrievability * 100);
          const stroke =
            selectedTopicId === topic.id
              ? "#3b82f6"
              : topic.flagged_weak
              ? "#e11d48"
              : topic.strength_color === "emerald"
              ? "#10b981"
              : topic.strength_color === "amber"
              ? "#f59e0b"
              : "#ef4444";
          const fill =
            selectedTopicId === topic.id
              ? isDark
                ? "#1e3a8a"
                : "#eff6ff"
              : isDark
              ? "#0f172a"
              : "#ffffff";
          const barFill =
            topic.strength_color === "emerald"
              ? "#10b981"
              : topic.strength_color === "amber"
              ? "#f59e0b"
              : "#ef4444";

          return (
            <g
              key={topic.slug}
              transform={`translate(${x}, ${y})`}
              onClick={() => onSelectTopic(topic)}
              className="cursor-pointer"
            >
              <rect
                width={layout.nodeW}
                height={layout.nodeH}
                rx={10}
                fill={fill}
                stroke={stroke}
                strokeWidth={selectedTopicId === topic.id ? 2.5 : 1.75}
              />
              <text x={10} y={22} fontSize={12} fontWeight={600} fill={isDark ? "#f1f5f9" : "#0f172a"}>
                {topic.title.length > 24 ? `${topic.title.slice(0, 23)}…` : topic.title}
              </text>
              <text x={10} y={40} fontSize={10.5} fill={isDark ? "#94a3b8" : "#64748b"}>
                R={pct}% · S={topic.fsrs_stability.toFixed(1)}d {topic.flagged_weak ? "· WEAK" : ""}
              </text>
              <rect x={10} y={50} width={layout.nodeW - 20} height={6} rx={3} fill={isDark ? "#1e293b" : "#f1f5f9"} />
              <rect
                x={10}
                y={50}
                width={Math.max(8, ((layout.nodeW - 20) * pct) / 100)}
                height={6}
                rx={3}
                fill={barFill}
              />
            </g>
          );
        })}
      </svg>
    </div>
  );
}
