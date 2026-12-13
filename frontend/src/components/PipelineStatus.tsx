"use client";

import React from "react";
import { CheckCircle2, Cpu, ShieldCheck, AlertTriangle, Loader2, ArrowRight } from "lucide-react";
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
  const escStep = trace.find((t) => t.step === "agent2_escalate_frontier");
  const sympyStep = trace.find((t) => t.step === "sympy_reverify") || trace.find((t) => t.step === "sympy_verify");
  const agent1Step =
    trace.find((t) => t.step === "agent1_grade") || trace.find((t) => t.step === "deterministic_grader");

  const stage1Done = Boolean(agent2Step) || agent2Status === "READY";
  const stage2Done = Boolean(sympyStep) || Boolean(escStep) || (agent2Status === "READY" && agent2SympyVerified);
  const stage3Done = Boolean(agent1Step);

  return (
    <div className="rounded-xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-2.5">
        <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">
          Isolated Two-Agent Pipeline
        </span>
        {trace.length > 0 && (
          <span className="font-mono text-xs text-slate-600 dark:text-slate-300">
            Total pipeline cost:{" "}
            <strong className="text-slate-900 dark:text-slate-100">
              ${trace.reduce((acc, s) => acc + (s.cost_usd || 0), 0).toFixed(5)}
            </strong>
          </span>
        )}
      </div>

      <div className="grid grid-cols-1 md:grid-cols-[1fr_auto_1fr_auto_1fr] items-center gap-2">
        {/* Stage 1: Agent 2 */}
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
              <Loader2 className="h-3.5 w-3.5 animate-spin text-blue-600 dark:text-blue-400" />
            ) : stage1Done ? (
              <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <Cpu className="h-3.5 w-3.5 text-slate-400" />
            )}
            Agent 2: Blind Reference Solve
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            <span>{agent2Step?.model || (agent2Status === "READY" ? "cached READY" : "isolated firewall")}</span>
            {agent2Step?.cost_usd !== undefined && (
              <span className="rounded bg-white px-1.5 py-0.5 border border-slate-200 dark:bg-slate-900 dark:border-slate-700">
                ${agent2Step.cost_usd.toFixed(5)}
              </span>
            )}
          </div>
        </div>

        <ArrowRight className="hidden md:block h-4 w-4 text-slate-400 mx-auto" />

        {/* Stage 2: SymPy Verify / Escalate */}
        <div
          className={`rounded-lg border p-2.5 text-xs ${
            runningStage === "sympy"
              ? "border-blue-400 bg-blue-50 dark:border-blue-600 dark:bg-blue-950/60"
              : escStep
              ? "border-amber-300 bg-amber-50/70 dark:border-amber-700 dark:bg-amber-950/40"
              : stage2Done
              ? "border-emerald-200 bg-emerald-50/50 dark:border-emerald-800 dark:bg-emerald-950/40"
              : "border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-800/60"
          }`}
        >
          <div className="flex items-center gap-1.5 font-semibold text-slate-800 dark:text-slate-100">
            {runningStage === "sympy" ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin text-blue-600 dark:text-blue-400" />
            ) : escStep ? (
              <AlertTriangle className="h-3.5 w-3.5 text-amber-600 dark:text-amber-400" />
            ) : stage2Done ? (
              <ShieldCheck className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <ShieldCheck className="h-3.5 w-3.5 text-slate-400" />
            )}
            SymPy Verify / Escalate
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            <span>
              {escStep
                ? `Escalated -> ${escStep.model}`
                : sympyStep
                ? `SymPy ${sympyStep.status}`
                : agent2SympyVerified
                ? "Verified ($0)"
                : "5s sandbox"}
            </span>
            {escStep?.cost_usd !== undefined && (
              <span className="rounded bg-white px-1.5 py-0.5 border border-amber-200 dark:bg-slate-900 dark:border-amber-800">
                +${escStep.cost_usd.toFixed(5)}
              </span>
            )}
          </div>
        </div>

        <ArrowRight className="hidden md:block h-4 w-4 text-slate-400 mx-auto" />

        {/* Stage 3: Agent 1 */}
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
            {runningStage === "agent1" ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin text-blue-600 dark:text-blue-400" />
            ) : stage3Done ? (
              <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <Cpu className="h-3.5 w-3.5 text-slate-400" />
            )}
            Agent 1: Grade vs. Reference
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-slate-600 dark:text-slate-300">
            <span>{agent1Step?.model || "waits for Agent 2 READY"}</span>
            {agent1Step?.cost_usd !== undefined && (
              <span className="rounded bg-white px-1.5 py-0.5 border border-slate-200 dark:bg-slate-900 dark:border-slate-700">
                ${agent1Step.cost_usd.toFixed(5)}
              </span>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
