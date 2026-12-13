"use client";

import React, { useState } from "react";
import { Loader2 } from "lucide-react";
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
  hintTiersUnlocked: _hintTiersUnlocked,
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

  const modAttempts = failedAttempts % 3;

  return (
    <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-4 space-y-3 dark:border-slate-800 dark:bg-slate-900/60">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-600 dark:text-slate-300">
        <span>
          Solution has been pre-generated (hidden). Every 3 attempts unlocks a Socratic hint or 1 step.
        </span>
        <span className="font-mono text-[11px] text-slate-400 dark:text-slate-500 shrink-0">
          {modAttempts}/3 toward next hint
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={handleStreamHint}
          disabled={!hintGateUnlocked || hintBusy}
          className="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-40 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-slate-200"
        >
          {hintBusy && <Loader2 className="h-3 w-3 animate-spin" />}
          Socratic Hint
        </button>

        <button
          type="button"
          onClick={handleRevealStep}
          disabled={!hintGateUnlocked || stepBusy}
          className="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
        >
          {stepBusy && <Loader2 className="h-3 w-3 animate-spin" />}
          Show 1 Step
        </button>

        <button
          type="button"
          onClick={handleRevealFull}
          disabled={revealBusy}
          className="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-500 hover:text-slate-800 hover:bg-slate-50 disabled:opacity-40 ml-auto dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:text-slate-200 dark:hover:bg-slate-800"
        >
          {revealBusy && <Loader2 className="h-3 w-3 animate-spin" />}
          Reveal Solution
        </button>
      </div>

      {streamingHint && (
        <div className="rounded-md border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-950">
          <div className="text-[11px] font-semibold text-slate-500 dark:text-slate-400 mb-1">
            Socratic Hint
          </div>
          <MathRenderer content={streamingHint} className="text-sm" />
        </div>
      )}

      {revealedSteps.length > 0 && (
        <div className="space-y-2">
          {revealedSteps.map((st, i) => (
            <div
              key={i}
              className="rounded-md border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-950"
            >
              <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 mb-1">
                Step {st.index || i + 1}: {st.title}
              </div>
              <MathRenderer content={st.content_markdown} className="text-sm" />
            </div>
          ))}
        </div>
      )}

      {error && <p className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}
    </div>
  );
}
