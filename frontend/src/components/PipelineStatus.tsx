"use client";

import React from "react";
import { CheckCircle2, Cpu, ShieldCheck, Loader2, ArrowRight, Sparkles } from "lucide-react";
import { PipelineStep } from "@/lib/api";

interface PipelineStatusProps {
  trace: PipelineStep[];
  runningStage?: "idle" | "agent2" | "sympy" | "agent1" | "transcribe";
  agent2Status?: string;
  agent2SympyVerified?: boolean;
}

export function PipelineStatus({
  trace,
  runningStage = "idle",
  agent2Status = "NONE",
  agent2SympyVerified = false,
}: PipelineStatusProps) {
  const agent2Step = trace.find((t) => t.step === "agent2_blind_solve");
  const retryStep = trace.find((t) => t.step === "agent2_retry_high");
  const sympyStep = trace.find((t) => t.step === "sympy_reverify") || trace.find((t) => t.step === "sympy_verify");
  const agent1Step =
    trace.find((t) => t.step === "agent1_grade") || trace.find((t) => t.step === "deterministic_grader");

  const stage1Done = Boolean(agent2Step) || agent2Status === "READY";
  const stage2Done = Boolean(sympyStep) || Boolean(retryStep) || (agent2Status === "READY" && agent2SympyVerified);
  const stage3Done = Boolean(agent1Step);

  return (
    <div className="rounded-xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-2.5">
        <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
          Two-Agent Pipeline + Socratic Hints
        </span>
        <div className="flex items-center gap-3 font-mono text-xs text-slate-600 dark:text-slate-300">
          <span className="inline-flex items-center gap-1 rounded bg-indigo-50 px-2 py-0.5 text-[11px] text-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-300">
            <Sparkles className="h-3 w-3" /> Socratic Hints: hydrogen/high
          </span>
          {trace.length > 0 && (
            <span>
              Cost: <strong className="text-slate-900 dark:text-slate-100">${trace.reduce((a, s) => a + (s.cost_usd || 0), 0).toFixed(5)}</strong>
            </span>
          )}
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-[1fr_auto_1fr_auto_1fr] items-center gap-2">
        <div
          className={`rounded-lg border p-2.5 text-xs ${
            runningStage === "agent2"
              ? "border-blue-400 bg-blue-50 dark:border-blue-600 dark:bg-blue-950/60"
              : stage1Done
              ? "border-emerald-200 bg-emerald-50/50 dark:border-emerald-800 dark:bg-emerald-950/40"
              : "border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-800/60"
          }`}
        >
          <div className="flex items-center gap-1.5 font-semibold text-slate-800 dark:text-slate-100">
            {runningStage === "agent2" ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin text-blue-600" />
            ) : stage1Done ? (
              <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <Cpu className="h-3.5 w-3.5 text-slate-400" />
            )}
            Agent 2: neon/medium
          </div>
          <div className="mt-1 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            {agent2Step ? `${agent2Step.model}/${agent2Step.thinking_level} (${agent2Step.latency_ms ?? 0}ms)` : agent2Status === "READY" ? "Cached READY" : "Dwell prefetch (15s)"}
          </div>
        </div>

        <ArrowRight className="hidden md:block h-4 w-4 text-slate-400 mx-auto" />

        <div
          className={`rounded-lg border p-2.5 text-xs ${
            runningStage === "sympy"
              ? "border-blue-400 bg-blue-50 dark:border-blue-600 dark:bg-blue-950/60"
              : stage2Done
              ? "border-emerald-200 bg-emerald-50/50 dark:border-emerald-800 dark:bg-emerald-950/40"
              : "border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-800/60"
          }`}
        >
          <div className="flex items-center gap-1.5 font-semibold text-slate-800 dark:text-slate-100">
            <ShieldCheck className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            Warm SymPy Verify
          </div>
          <div className="mt-1 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            {retryStep
              ? `Retried high (${sympyStep?.status || "ok"})`
              : sympyStep
              ? `SymPy ${sympyStep.status} (${sympyStep.latency_ms ?? 0}ms)`
              : agent2SympyVerified
              ? "Verified (<10ms)"
              : "Warm worker ready"}
          </div>
        </div>

        <ArrowRight className="hidden md:block h-4 w-4 text-slate-400 mx-auto" />

        <div
          className={`rounded-lg border p-2.5 text-xs ${
            runningStage === "agent1"
              ? "border-blue-400 bg-blue-50 dark:border-blue-600 dark:bg-blue-950/60"
              : stage3Done
              ? "border-emerald-200 bg-emerald-50/50 dark:border-emerald-800 dark:bg-emerald-950/40"
              : "border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-800/60"
          }`}
        >
          <div className="flex items-center gap-1.5 font-semibold text-slate-800 dark:text-slate-100">
            <Cpu className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            Agent 1: Grade vs. Ref
          </div>
          <div className="mt-1 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            {agent1Step ? `${agent1Step.model} (${agent1Step.latency_ms ?? 0}ms)` : "Waits for Agent 2 READY"}
          </div>
        </div>
      </div>
    </div>
  );
}
