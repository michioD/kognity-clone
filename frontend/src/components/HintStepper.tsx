"use client";

import React, { useState } from "react";
import { Eye, HelpCircle, ListOrdered, Loader2, Sparkles } from "lucide-react";
import { apiFetch, consumeSseStream } from "@/lib/api";
import { MathRenderer } from "./MathRenderer";

interface HintStepperProps {
  problemId: number;
  failedAttempts: number;
  hintGateUnlocked: boolean;
  hintTiersUnlocked: number;
  revealedSteps: Array<{ index: number; title: string; content_markdown: string }>;
  onUpdated: () => void;
  onSolutionRevealed: (sol: { solution_markdown: string; final_answer: string; model_used: string }) => void;
}

export function HintStepper({
  problemId,
  failedAttempts,
  hintGateUnlocked,
  hintTiersUnlocked,
  revealedSteps,
  onUpdated,
  onSolutionRevealed,
}: HintStepperProps) {
  const [streamingHint, setStreamingHint] = useState("");
  const [hintBusy, setHintBusy] = useState(false);
  const [stepBusy, setStepBusy] = useState(false);
  const [revealBusy, setRevealBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleStreamHint = async () => {
    setHintBusy(true);
    setStreamingHint("");
    setError(null);
    try {
      await consumeSseStream(`/api/hints/${problemId}/socratic`, { user_question: "" }, (evt) => {
        if (evt.event === "delta" && typeof evt.text === "string") {
          setStreamingHint((prev) => prev + evt.text);
        } else if (evt.event === "error") {
          setError(String(evt.error || "Hint stream error"));
        }
      });
      onUpdated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to stream Socratic hint");
    } finally {
      setHintBusy(false);
    }
  };

  const handleRevealStep = async () => {
    setStepBusy(true);
    setError(null);
    try {
      await apiFetch(`/api/hints/${problemId}/reveal-step`, { method: "POST" });
      onUpdated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reveal step");
    } finally {
      setStepBusy(false);
    }
  };

  const handleRevealFull = async () => {
    setRevealBusy(true);
    setError(null);
    try {
      const res = await apiFetch<{ solution_markdown: string; final_answer: string; model_used: string }>(
        `/api/problems/${problemId}/reveal`,
        { method: "POST" }
      );
      onSolutionRevealed(res);
      onUpdated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reveal solution");
    } finally {
      setRevealBusy(false);
    }
  };

  const nextUnlockAt = (Math.floor(failedAttempts / 3) + 1) * 3;

  return (
    <div className="rounded-2xl border border-slate-200 bg-slate-50/70 p-4 space-y-3 dark:border-slate-800 dark:bg-slate-800/40">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-bold text-slate-800 dark:text-slate-100">
          <HelpCircle className="h-4 w-4 text-indigo-600 dark:text-indigo-400" />
          3-Attempt Socratic Hint Gate (gemini-4-hydrogen · high)
        </div>
        <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
          Failures: {failedAttempts} · Tiers unlocked: {hintTiersUnlocked} (next at {nextUnlockAt})
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={handleStreamHint}
          disabled={!hintGateUnlocked || hintBusy}
          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-indigo-700 disabled:opacity-40"
        >
          {hintBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
          Get Socratic Hint (SSE)
        </button>

        <button
          type="button"
          onClick={handleRevealStep}
          disabled={!hintGateUnlocked || stepBusy}
          className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-300 bg-white px-3 py-1.5 text-xs font-semibold text-indigo-800 hover:bg-indigo-50 disabled:opacity-40 dark:border-indigo-700 dark:bg-slate-900 dark:text-indigo-300 dark:hover:bg-indigo-950/60"
        >
          {stepBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ListOrdered className="h-3.5 w-3.5" />}
          Reveal Next Single Step
        </button>

        <button
          type="button"
          onClick={handleRevealFull}
          disabled={revealBusy}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-100 disabled:opacity-40 ml-auto dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          {revealBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Eye className="h-3.5 w-3.5" />}
          Reveal Full Solution (caps credit at 25%)
        </button>
      </div>

      {!hintGateUnlocked && (
        <p className="text-[11px] text-slate-500 dark:text-slate-400">
          Hints and single-step reveals unlock every 3 failed attempts (attempts 3, 6, 9) to maximize active recall.
        </p>
      )}

      {streamingHint && (
        <div className="rounded-xl border border-indigo-200 bg-white p-3.5 dark:border-indigo-800 dark:bg-slate-900">
          <div className="text-[10px] font-bold uppercase tracking-wider text-indigo-700 dark:text-indigo-300 mb-1">
            Live Socratic Hint
          </div>
          <MathRenderer content={streamingHint} />
        </div>
      )}

      {revealedSteps.length > 0 && (
        <div className="space-y-2">
          {revealedSteps.map((st, i) => (
            <div key={i} className="rounded-xl border border-emerald-200 bg-white p-3 dark:border-emerald-900 dark:bg-slate-900">
              <div className="text-xs font-bold text-emerald-800 dark:text-emerald-300 mb-1">
                Step {st.index || i + 1}: {st.title}
              </div>
              <MathRenderer content={st.content_markdown} />
            </div>
          ))}
        </div>
      )}

      {error && <p className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}
    </div>
  );
}
