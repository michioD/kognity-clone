"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import {
  ArrowLeft,
  CheckCircle2,
  Clock,
  Cpu,
  Eye,
  Loader2,
  Send,
  ShieldCheck,
  AlertCircle,
  Pause,
} from "lucide-react";
import { apiFetch, AttemptOut, ExerciseOut, PipelineStep, ReferenceSolutionOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { MathRenderer } from "@/components/MathRenderer";
import { PipelineStatus } from "@/components/PipelineStatus";
import { DiagramUploader } from "@/components/DiagramUploader";

function formatClock(sec: number): string {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export default function PracticeArenaPage() {
  const params = useParams<{ exerciseId: string }>();
  const exerciseId = Number(params.exerciseId);
  const { refreshUsage } = useAppContext();

  const [exercise, setExercise] = useState<ExerciseOut | null>(null);
  const [answer, setAnswer] = useState("");
  const [attempt, setAttempt] = useState<AttemptOut | null>(null);
  const [presolvedRef, setPresolvedRef] = useState<ReferenceSolutionOut | null>(null);
  const [trace, setTrace] = useState<PipelineStep[]>([]);
  const [stage, setStage] = useState<"idle" | "agent2" | "sympy" | "agent1" | "transcribe">("idle");
  const [showRef, setShowRef] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Active Stopwatch (pauses automatically on tab blur or 2m idle)
  const [activeSeconds, setActiveSeconds] = useState(0);
  const [paused, setPaused] = useState(false);
  const lastActivityRef = useRef<number>(Date.now());

  const loadExercise = useCallback(async () => {
    const ex = await apiFetch<ExerciseOut>(`/api/exercises/${exerciseId}?lazy_ocr=true`);
    setExercise(ex);
    const priorAttempts = await apiFetch<AttemptOut[]>(`/api/grading/attempts?exercise_id=${exerciseId}`);
    if (priorAttempts.length > 0 && priorAttempts[0].status === "graded") {
      setAttempt(priorAttempts[0]);
      setTrace(priorAttempts[0].pipeline_trace || []);
      if (priorAttempts[0].reference_solution) {
        setPresolvedRef(priorAttempts[0].reference_solution);
      }
    }
  }, [exerciseId]);

  useEffect(() => {
    loadExercise();
  }, [loadExercise]);

  useEffect(() => {
    const bump = () => {
      lastActivityRef.current = Date.now();
    };
    const onVisibility = () => {
      setPaused(document.hidden);
      if (!document.hidden) bump();
    };
    window.addEventListener("mousemove", bump);
    window.addEventListener("keydown", bump);
    document.addEventListener("visibilitychange", onVisibility);

    const interval = setInterval(() => {
      const idleMs = Date.now() - lastActivityRef.current;
      const isIdle = document.hidden || idleMs > 120_000;
      setPaused(isIdle);
      if (!isIdle) {
        setActiveSeconds((s) => s + 1);
      }
    }, 1000);

    return () => {
      clearInterval(interval);
      window.removeEventListener("mousemove", bump);
      window.removeEventListener("keydown", bump);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  const handlePresolve = async () => {
    setStage("agent2");
    setError(null);
    try {
      const res = await apiFetch<{ reference_solution: ReferenceSolutionOut; pipeline_trace: PipelineStep[] }>(
        `/api/exercises/${exerciseId}/presolve`,
        { method: "POST" }
      );
      setPresolvedRef(res.reference_solution);
      setTrace(res.pipeline_trace);
      await loadExercise();
      await refreshUsage();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Pre-solve failed");
    } finally {
      setStage("idle");
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!answer.trim()) return;
    setError(null);
    setStage(exercise?.reference_status === "READY" ? "agent1" : "agent2");
    try {
      const graded = await apiFetch<AttemptOut>("/api/grading/submit", {
        method: "POST",
        body: JSON.stringify({
          exercise_id: exerciseId,
          user_answer_text: answer,
          active_seconds: activeSeconds,
        }),
      });
      setAttempt(graded);
      setTrace(graded.pipeline_trace || []);
      if (graded.reference_solution) {
        setPresolvedRef(graded.reference_solution);
      }
      setShowRef(true);
      await loadExercise();
      await refreshUsage();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Submission grading failed");
    } finally {
      setStage("idle");
    }
  };

  if (!exercise) {
    return (
      <div className="flex items-center justify-center py-20 text-sm text-slate-500">
        <Loader2 className="h-5 w-5 animate-spin mr-2" /> Loading exercise &amp; running lazy local OCR...
      </div>
    );
  }

  const activeRef = attempt?.reference_solution || presolvedRef;

  return (
    <div className="space-y-5 max-w-5xl mx-auto">
      {/* Top Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link
          href="/"
          className="inline-flex items-center gap-1.5 text-xs font-semibold text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
        >
          <ArrowLeft className="h-4 w-4" /> Back to Dashboard
        </Link>

        <div className="flex items-center gap-2.5">
          <div
            className={`inline-flex items-center gap-1.5 rounded-full border px-3 py-1 font-mono text-xs ${
              paused
                ? "border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/60 dark:text-amber-300"
                : "border-slate-200 bg-white text-slate-800 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
            }`}
            title="Active stopwatch automatically pauses on tab blur or 2m idle"
          >
            {paused ? <Pause className="h-3.5 w-3.5" /> : <Clock className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400" />}
            {formatClock(activeSeconds)}
            {paused && <span className="text-[10px]">paused</span>}
          </div>

          <button
            type="button"
            onClick={handlePresolve}
            disabled={stage !== "idle"}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
          >
            <Cpu className="h-3.5 w-3.5 text-indigo-600 dark:text-indigo-400" />
            {exercise.reference_status === "READY" ? "Agent 2 Cached" : "Pre-solve (Agent 2)"}
          </button>
        </div>
      </div>

      {/* Live Two-Agent Pipeline Status */}
      <PipelineStatus
        trace={trace}
        runningStage={stage}
        agent2Status={exercise.reference_status}
        agent2SympyVerified={exercise.reference_sympy_verified}
      />

      {/* Problem Statement Card */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs space-y-3 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 pb-3 dark:border-slate-800">
          <div>
            <div className="flex flex-wrap items-center gap-1.5 mb-1">
              <span className="rounded bg-blue-50 border border-blue-200 px-2 py-0.5 font-mono text-xs font-bold text-blue-700 dark:bg-blue-950/60 dark:border-blue-800 dark:text-blue-300">
                {exercise.difficulty_tier}
              </span>
              <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                {exercise.source_type}
              </span>
              {exercise.has_deterministic_grader && (
                <span className="rounded bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:bg-emerald-950/60 dark:border-emerald-800 dark:text-emerald-300">
                  $0 Deterministic Grader Available
                </span>
              )}
              {exercise.has_figure && (
                <span className="rounded bg-purple-50 border border-purple-200 px-2 py-0.5 text-[11px] font-semibold text-purple-700 dark:bg-purple-950/60 dark:border-purple-800 dark:text-purple-300">
                  Figure Preserved
                </span>
              )}
            </div>
            <h1 className="text-lg font-extrabold text-slate-900 dark:text-slate-100">{exercise.title}</h1>
          </div>
          {exercise.topic_title && (
            <span className="text-xs font-medium text-slate-500 dark:text-slate-400">{exercise.topic_title}</span>
          )}
        </div>

        <MathRenderer content={exercise.problem_markdown} />

        {exercise.crop_image_url && !exercise.problem_markdown.includes(exercise.crop_image_url) && (
          <details className="pt-2">
            <summary className="cursor-pointer text-xs font-medium text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200">
              View original 150 DPI PDF crop
            </summary>
            <img
              src={exercise.crop_image_url}
              alt="Original exercise crop"
              className="mt-2 max-h-96 rounded-lg border border-slate-200 bg-white dark:border-slate-700"
            />
          </details>
        )}
      </section>

      {/* Submission Panel: Typed/Symbolic + Handwritten Photo/Diagram */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs space-y-4 dark:border-slate-800 dark:bg-slate-900">
        <form onSubmit={handleSubmit} className="space-y-3">
          <div className="flex items-center justify-between">
            <label className="text-xs font-bold uppercase tracking-wider text-slate-600 dark:text-slate-300">
              Your Answer or Step-by-Step Derivation
            </label>
            <span className="text-[11px] text-slate-400 dark:text-slate-500">
              Exact numbers, hex/binary, SymPy expressions ($0), or full worded derivations (Agent 1)
            </span>
          </div>
          <textarea
            rows={4}
            value={answer}
            onChange={(e) => setAnswer(e.target.value)}
            placeholder="Enter final answer (e.g., 0x007302B3, 0.6667, (x+1)^2) or write your full derivation..."
            className="w-full rounded-xl border border-slate-300 p-3 font-mono text-sm text-slate-900 focus:border-blue-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-500"
          />
          <div className="flex items-center justify-end gap-2">
            <button
              type="submit"
              disabled={!answer.trim() || stage !== "idle"}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-5 py-2 text-xs font-semibold text-white hover:bg-blue-700 disabled:opacity-40"
            >
              {stage !== "idle" ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Send className="h-3.5 w-3.5" />}
              Submit &amp; Grade
            </button>
          </div>
        </form>

        <DiagramUploader
          exerciseId={exerciseId}
          activeSeconds={activeSeconds}
          onStageChange={(s) => setStage(s)}
          onGraded={async (graded) => {
            setAttempt(graded);
            setTrace(graded.pipeline_trace || []);
            if (graded.reference_solution) setPresolvedRef(graded.reference_solution);
            setShowRef(true);
            await loadExercise();
            await refreshUsage();
          }}
        />

        {error && (
          <div className="flex items-center gap-2 rounded-lg border border-rose-200 bg-rose-50 px-3.5 py-2 text-xs font-medium text-rose-800 dark:border-rose-900 dark:bg-rose-950/60 dark:text-rose-300">
            <AlertCircle className="h-4 w-4 shrink-0" />
            {error}
          </div>
        )}
      </section>

      {/* Graded Verdict & Feedback */}
      {attempt && attempt.status === "graded" && (
        <section
          className={`rounded-2xl border p-5 space-y-3 ${
            attempt.is_correct
              ? "border-emerald-300 bg-emerald-50/50 dark:border-emerald-800 dark:bg-emerald-950/30"
              : "border-amber-300 bg-amber-50/50 dark:border-amber-800 dark:bg-amber-950/30"
          }`}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              {attempt.is_correct ? (
                <CheckCircle2 className="h-5 w-5 text-emerald-600 dark:text-emerald-400" />
              ) : (
                <AlertCircle className="h-5 w-5 text-amber-600 dark:text-amber-400" />
              )}
              <span className="text-base font-extrabold text-slate-900 dark:text-slate-100">
                Verdict: {attempt.verdict} ({Math.round(attempt.score * 100)}%)
              </span>
            </div>
            <div className="flex items-center gap-2 font-mono text-xs text-slate-600 dark:text-slate-300">
              <span>Grader: {attempt.grader_model}</span>
              <span>·</span>
              <span>Cost: ${attempt.total_cost_usd.toFixed(5)}</span>
            </div>
          </div>

          <MathRenderer content={attempt.feedback_markdown} />

          {attempt.error_location && (
            <div className="rounded-lg bg-white/80 border border-amber-200 px-3 py-2 text-xs text-amber-900 dark:bg-slate-900/80 dark:border-amber-800 dark:text-amber-200">
              <strong>Error Location:</strong> {attempt.error_location}
            </div>
          )}

          {attempt.socratic_hint && !attempt.is_correct && (
            <div className="rounded-lg bg-indigo-50 border border-indigo-200 px-3 py-2 text-xs text-indigo-900 dark:bg-indigo-950/50 dark:border-indigo-800 dark:text-indigo-200">
              <strong>Socratic Hint:</strong> {attempt.socratic_hint}
            </div>
          )}

          {attempt.rubric_breakdown && attempt.rubric_breakdown.length > 0 && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-2">
              {attempt.rubric_breakdown.map((r, i) => (
                <div key={i} className="rounded-lg border border-slate-200 bg-white p-2.5 text-xs dark:border-slate-700 dark:bg-slate-900">
                  <div className="flex items-center justify-between font-mono font-semibold text-slate-800 dark:text-slate-100">
                    <span>{r.milestone_id || `Milestone ${i + 1}`}</span>
                    <span>
                      {r.awarded}/{r.max_weight}
                    </span>
                  </div>
                  <p className="mt-1 text-slate-600 dark:text-slate-300">{r.note}</p>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* Agent 2 Blind Reference Solution */}
      {activeRef && (
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs space-y-3 dark:border-slate-800 dark:bg-slate-900">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
              <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">Agent 2 Blind Reference Solution</h2>
              <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                {activeRef.model_used} ({activeRef.thinking_level})
              </span>
              {activeRef.sympy_verified && (
                <span className="rounded bg-emerald-100 px-2 py-0.5 font-mono text-[11px] font-semibold text-emerald-800 dark:bg-emerald-950/70 dark:text-emerald-300">
                  SymPy Verified ✓
                </span>
              )}
              {activeRef.escalated && (
                <span className="rounded bg-amber-100 px-2 py-0.5 font-mono text-[11px] font-semibold text-amber-800 dark:bg-amber-950/70 dark:text-amber-300">
                  Escalated to Frontier
                </span>
              )}
            </div>
            <button
              type="button"
              onClick={() => setShowRef((v) => !v)}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-semibold text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800"
            >
              <Eye className="h-3.5 w-3.5" /> {showRef ? "Hide" : "Reveal"} Reference
            </button>
          </div>

          {showRef && (
            <div className="space-y-3 pt-2 border-t border-slate-100 dark:border-slate-800">
              <MathRenderer content={activeRef.solution_markdown} />
              <div className="rounded-lg bg-slate-50 border border-slate-200 px-3 py-2 font-mono text-xs text-slate-800 dark:bg-slate-950 dark:border-slate-800 dark:text-slate-200">
                Canonical Answer: <strong>{activeRef.final_answer}</strong>
              </div>
              {activeRef.sympy_code && (
                <details>
                  <summary className="cursor-pointer text-xs font-mono text-slate-500 dark:text-slate-400">
                    Inspect SymPy Verification Script
                  </summary>
                  <pre className="mt-2 overflow-x-auto rounded-lg bg-slate-900 p-3 font-mono text-xs text-slate-100 dark:bg-slate-950">
                    {activeRef.sympy_code}
                  </pre>
                </details>
              )}
            </div>
          )}
        </section>
      )}
    </div>
  );
}
