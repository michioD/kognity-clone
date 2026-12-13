"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  ArrowLeft,
  ArrowRight,
  Camera,
  CheckCircle2,
  Clock,
  Eye,
  FileCode2,
  Loader2,
  Pause,
  RefreshCw,
  Send,
  ShieldAlert,
  Sparkles,
  AlertCircle,
} from "lucide-react";
import { apiFetch, AttemptOut, ProblemDetailOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { MathRenderer } from "@/components/MathRenderer";
import { ReadingSidebar } from "@/components/ReadingSidebar";
import { HintStepper } from "@/components/HintStepper";
import { StuckEasyDrawer } from "@/components/StuckEasyDrawer";
import { DiagramUploader } from "@/components/DiagramUploader";
import { PipelineStatus } from "@/components/PipelineStatus";

function formatMmSs(totalSec: number): string {
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

function tierBadgeStyle(tier: string): string {
  if (tier === "easy") {
    return "bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800";
  }
  if (tier === "medium") {
    return "bg-amber-50 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300 border-amber-200 dark:border-amber-800";
  }
  return "bg-rose-50 dark:bg-rose-950/60 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-800";
}

function capitalizeTier(tier: string): string {
  return tier.charAt(0).toUpperCase() + tier.slice(1);
}

export default function PracticeArenaPage() {
  const params = useParams<{ courseId: string; problemId: string }>();
  const courseId = Number(params.courseId);
  const problemId = Number(params.problemId);

  const { simulateDays, refreshUsage } = useAppContext();

  const [problem, setProblem] = useState<ProblemDetailOut | null>(null);
  const [attempts, setAttempts] = useState<AttemptOut[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [inputMode, setInputMode] = useState<"text" | "photo">("text");
  const [answerText, setAnswerText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [variantBusy, setVariantBusy] = useState(false);
  const [runningStage, setRunningStage] = useState<
    "idle" | "agent2" | "sympy" | "agent1" | "transcribe"
  >("idle");
  const [revealedSolution, setRevealedSolution] = useState<{
    solution_markdown: string;
    final_answer: string;
    model_used: string;
  } | null>(null);
  const [selectedKcFilter, setSelectedKcFilter] = useState<string | null>(null);

  // Active stopwatch (pauses on tab blur / 2m idle)
  const [activeSeconds, setActiveSeconds] = useState(0);
  const [isPaused, setIsPaused] = useState(false);
  const lastActivityRef = useRef<number>(Date.now());
  const prefetchFiredRef = useRef<number | null>(null);

  const loadProblem = useCallback(async () => {
    if (!problemId || Number.isNaN(problemId)) return;
    setLoading(true);
    setError(null);
    try {
      const [prob, hist] = await Promise.all([
        apiFetch<ProblemDetailOut>(
          `/api/problems/${problemId}?lazy_ocr=true&simulate_days=${simulateDays}`
        ),
        apiFetch<AttemptOut[]>(`/api/grading/attempts?problem_id=${problemId}`).catch(
          () => []
        ),
      ]);
      setProblem(prob);
      setAttempts(hist);
      setActiveSeconds(prob.active_seconds || 0);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Failed to load problem");
    } finally {
      setLoading(false);
    }
  }, [problemId, simulateDays]);

  useEffect(() => {
    prefetchFiredRef.current = null;
    setRevealedSolution(null);
    setSelectedKcFilter(null);
    setAnswerText("");
    loadProblem();
  }, [loadProblem]);

  // Stopwatch loop with tab blur + 2m idle auto-pause
  useEffect(() => {
    const bumpActivity = () => {
      lastActivityRef.current = Date.now();
      setIsPaused(false);
    };
    const handleVisibility = () => {
      if (document.hidden) {
        setIsPaused(true);
      } else {
        bumpActivity();
      }
    };
    const handleBlur = () => setIsPaused(true);
    const handleFocus = () => bumpActivity();

    window.addEventListener("mousemove", bumpActivity, { passive: true });
    window.addEventListener("keydown", bumpActivity, { passive: true });
    window.addEventListener("focus", handleFocus);
    window.addEventListener("blur", handleBlur);
    document.addEventListener("visibilitychange", handleVisibility);

    const interval = setInterval(() => {
      const idleMs = Date.now() - lastActivityRef.current;
      const paused = document.hidden || !document.hasFocus() || idleMs > 120_000;
      setIsPaused(paused);
      if (!paused) {
        setActiveSeconds((s) => s + 1);
      }
    }, 1000);

    return () => {
      clearInterval(interval);
      window.removeEventListener("mousemove", bumpActivity);
      window.removeEventListener("keydown", bumpActivity);
      window.removeEventListener("focus", handleFocus);
      window.removeEventListener("blur", handleBlur);
      document.removeEventListener("visibilitychange", handleVisibility);
    };
  }, [problemId]);

  const triggerPrefetch = useCallback(async () => {
    if (!problem) return;
    if (problem.reference_status === "READY") return;
    if (prefetchFiredRef.current === problem.id) return;
    prefetchFiredRef.current = problem.id;
    try {
      setRunningStage("agent2");
      await apiFetch(`/api/problems/${problem.id}/prefetch`, { method: "POST" });
      await Promise.all([loadProblem(), refreshUsage()]);
    } catch {
      // silent background prefetch failure; submit will still trigger Agent 2
    } finally {
      setRunningStage("idle");
    }
  }, [problem, loadProblem, refreshUsage]);

  // 15-second dwell trigger for blind Agent 2 prefetch
  useEffect(() => {
    if (!problem || problem.conquered || problem.reference_status === "READY") return;
    if (prefetchFiredRef.current === problem.id) return;
    const timer = setTimeout(() => {
      triggerPrefetch();
    }, 15000);
    return () => clearTimeout(timer);
  }, [problem, triggerPrefetch]);

  const latestAttempt = attempts[0] || null;

  const activeFailedKcs = useMemo(() => {
    if (selectedKcFilter) return [selectedKcFilter];
    if (latestAttempt && !latestAttempt.is_correct && latestAttempt.failed_kc_ids?.length) {
      return latestAttempt.failed_kc_ids;
    }
    return [];
  }, [selectedKcFilter, latestAttempt]);

  const handleSubmitText = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!problem || !answerText.trim()) return;
    setSubmitting(true);
    setError(null);
    setRunningStage(problem.reference_status === "READY" ? "agent1" : "agent2");
    try {
      const attempt = await apiFetch<AttemptOut>("/api/grading/submit", {
        method: "POST",
        body: JSON.stringify({
          problem_id: problem.id,
          user_answer_text: answerText.trim(),
          active_seconds: activeSeconds,
        }),
      });
      setAttempts((prev) => [attempt, ...prev]);
      await Promise.all([loadProblem(), refreshUsage()]);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Grading failed");
    } finally {
      setSubmitting(false);
      setRunningStage("idle");
    }
  };

  const handlePhotoGraded = async (attempt: AttemptOut) => {
    setAttempts((prev) => [attempt, ...prev]);
    setRunningStage("idle");
    await Promise.all([loadProblem(), refreshUsage()]);
  };

  const handleNewVariant = async () => {
    if (!problem) return;
    setVariantBusy(true);
    setError(null);
    try {
      const updated = await apiFetch<ProblemDetailOut>(
        `/api/problems/${problem.id}/variant`,
        { method: "POST" }
      );
      setProblem(updated);
      setAnswerText("");
      setRevealedSolution(null);
      await refreshUsage();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Variant generation failed");
    } finally {
      setVariantBusy(false);
    }
  };

  if (loading && !problem) {
    return (
      <div className="py-16 flex items-center justify-center gap-2 text-sm text-slate-500 dark:text-slate-400">
        <Loader2 className="w-5 h-5 animate-spin" />
        Loading practice arena...
      </div>
    );
  }

  if (!problem) {
    return (
      <div className="space-y-4">
        <Link
          href={`/courses/${courseId}`}
          className="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
        >
          <ArrowLeft className="w-4 h-4" />
          Back to Course
        </Link>
        <div className="p-4 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
          {error || "Problem not found."}
        </div>
      </div>
    );
  }

  const unlockedSolution =
    revealedSolution ||
    ((problem.conquered || problem.solution_revealed) && latestAttempt?.reference_solution
      ? latestAttempt.reference_solution
      : null);

  return (
    <div className="space-y-5">
      {/* Top Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <Link
            href={`/courses/${courseId}`}
            className="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
          >
            <ArrowLeft className="w-4 h-4" />
            {problem.course_code}
          </Link>
          {problem.subtopic_title && (
            <span className="text-xs text-slate-400 dark:text-slate-500">
              / {problem.subtopic_title}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {/* Decoupled Conceptual Difficulty + Clock Estimate */}
          <span
            className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-semibold border ${tierBadgeStyle(
              problem.difficulty_tier
            )}`}
            title="Conceptual complexity tier decoupled from procedural clock time"
          >
            {capitalizeTier(problem.difficulty_tier)} · ~{problem.estimated_minutes}m
          </span>

          {problem.review_mode === "setup_only" && (
            <span className="px-2.5 py-1 rounded-full text-xs font-semibold bg-indigo-50 dark:bg-indigo-950/60 text-indigo-700 dark:text-indigo-300 border border-indigo-200 dark:border-indigo-800">
              Setup-Only Review
            </span>
          )}

          {/* Stopwatch Pill */}
          <span
            className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-mono border ${
              isPaused
                ? "bg-amber-50 dark:bg-amber-950/50 text-amber-700 dark:text-amber-300 border-amber-200 dark:border-amber-800"
                : "bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border-slate-200 dark:border-slate-700"
            }`}
            title="Active study stopwatch (auto-pauses on tab blur or 2m idle)"
          >
            {isPaused ? <Pause className="w-3.5 h-3.5" /> : <Clock className="w-3.5 h-3.5" />}
            {formatMmSs(activeSeconds)}
          </span>

          <button
            type="button"
            onClick={handleNewVariant}
            disabled={variantBusy}
            className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg text-xs font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60"
          >
            {variantBusy ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <RefreshCw className="w-3.5 h-3.5" />
            )}
            New Variant
          </button>
        </div>
      </div>

      {/* Variant Banner */}
      {problem.variant_banner && (
        <div className="flex items-center gap-2 px-4 py-2.5 rounded-xl bg-amber-50 dark:bg-amber-950/50 border border-amber-200 dark:border-amber-800 text-xs font-medium text-amber-800 dark:text-amber-200">
          <Sparkles className="w-4 h-4 shrink-0" />
          <span>{problem.variant_banner}</span>
        </div>
      )}

      {/* Setup-Only Short-Circuit Banner */}
      {problem.review_mode === "setup_only" && (
        <div className="flex items-center gap-2 px-4 py-2.5 rounded-xl bg-indigo-50 dark:bg-indigo-950/50 border border-indigo-200 dark:border-indigo-800 text-xs text-indigo-800 dark:text-indigo-200">
          <ShieldAlert className="w-4 h-4 shrink-0" />
          <span>
            <strong>Setup-Only Review Active:</strong> This high-clock single-KC problem only requires formulating the setup / first-step equations to restore retention.
          </span>
        </div>
      )}

      {/* Main 2-Column Layout */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        {/* Main Column */}
        <div className="lg:col-span-8 space-y-5">
          {/* Problem Card */}
          <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-6 shadow-xs space-y-4">
            <div className="flex items-start justify-between gap-3">
              <div>
                <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">
                  {problem.title}
                </h1>
                <div className="flex flex-wrap items-center gap-3 mt-1 text-xs text-slate-500 dark:text-slate-400">
                  <span>Source: {problem.source_type}</span>
                  <span>
                    Retention: {Math.round(problem.retrievability * 100)}% · Mastery:{" "}
                    {Math.round(problem.live_mastery * 100)}%
                  </span>
                  {problem.conquered && (
                    <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400 font-semibold">
                      <CheckCircle2 className="w-3.5 h-3.5" />
                      Conquered (E={problem.earned_credit.toFixed(2)})
                    </span>
                  )}
                </div>
              </div>
              {problem.active_variant_index > 0 && (
                <span className="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-xs font-mono text-slate-600 dark:text-slate-300">
                  Variant #{problem.active_variant_index}
                </span>
              )}
            </div>

            {problem.chapter_notation && (
              <div className="px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700 text-xs text-slate-700 dark:text-slate-300">
                <span className="font-semibold mr-1.5">Notation:</span>
                <MathRenderer content={problem.chapter_notation} className="inline" />
              </div>
            )}

            <div className="prose-sm max-w-none text-slate-800 dark:text-slate-200">
              <MathRenderer content={problem.problem_markdown} />
            </div>

            {problem.crop_image_url &&
              !problem.problem_markdown.includes(problem.crop_image_url) && (
                <div className="pt-2">
                  <img
                    src={problem.crop_image_url}
                    alt={problem.title}
                    className="max-h-96 rounded-lg border border-slate-200 dark:border-slate-700 bg-white"
                  />
                </div>
              )}
          </div>

          {/* Pipeline Status */}
          <PipelineStatus
            trace={latestAttempt?.pipeline_trace || []}
            runningStage={runningStage}
            agent2Status={problem.reference_status}
            agent2SympyVerified={problem.reference_sympy_verified}
          />

          {/* Multi-Modal Answer Composer */}
          <div className="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 shadow-xs space-y-4">
            <div className="flex items-center justify-between gap-3 border-b border-slate-100 dark:border-slate-800 pb-3">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setInputMode("text")}
                  className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                    inputMode === "text"
                      ? "bg-slate-900 dark:bg-emerald-600 text-white"
                      : "bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300"
                  }`}
                >
                  <FileCode2 className="w-3.5 h-3.5" />
                  Answer / Proof (Text &amp; LaTeX)
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setInputMode("photo");
                    triggerPrefetch();
                  }}
                  className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ${
                    inputMode === "photo"
                      ? "bg-slate-900 dark:bg-emerald-600 text-white"
                      : "bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300"
                  }`}
                >
                  <Camera className="w-3.5 h-3.5" />
                  Handwritten Photo / Diagram
                </button>
              </div>
              <span className="text-xs text-slate-400 dark:text-slate-500">
                Attempt #{problem.failed_attempts_current + 1}
              </span>
            </div>

            {inputMode === "text" ? (
              <form onSubmit={handleSubmitText} className="space-y-3">
                <textarea
                  rows={4}
                  value={answerText}
                  onChange={(e) => {
                    setAnswerText(e.target.value);
                    if (e.target.value.length >= 3) triggerPrefetch();
                  }}
                  placeholder={
                    problem.has_deterministic_grader
                      ? "Enter exact number, hex/bitstring, or symbolic expression (e.g., 0.75 or x^2 + 1)..."
                      : "Write your step-by-step derivation or formulation (supports $...$ LaTeX)..."
                  }
                  className="w-full px-3.5 py-2.5 rounded-xl border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800 text-sm text-slate-900 dark:text-slate-100 font-mono focus:outline-none focus:ring-2 focus:ring-emerald-500"
                />

                {answerText.includes("$") && (
                  <div className="rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800/50 p-3">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-400 mb-1">
                      LaTeX Preview
                    </div>
                    <MathRenderer content={answerText} className="text-sm" />
                  </div>
                )}

                <div className="flex items-center justify-between gap-3">
                  <span className="text-xs text-slate-500 dark:text-slate-400">
                    {problem.has_deterministic_grader
                      ? "Checked deterministically / SymPy first ($0 API cost)."
                      : "Graded against blind Agent 2 rubric."}
                  </span>
                  <button
                    type="submit"
                    disabled={submitting || !answerText.trim()}
                    className="inline-flex items-center gap-2 px-4 py-2 rounded-lg text-sm font-semibold bg-emerald-600 hover:bg-emerald-700 disabled:opacity-60 text-white transition-colors"
                  >
                    {submitting ? (
                      <Loader2 className="w-4 h-4 animate-spin" />
                    ) : (
                      <Send className="w-4 h-4" />
                    )}
                    Submit Answer
                  </button>
                </div>
              </form>
            ) : (
              <DiagramUploader
                problemId={problem.id}
                activeSeconds={activeSeconds}
                onGraded={handlePhotoGraded}
                onStageChange={(st) =>
                  setRunningStage(st === "idle" ? "idle" : st)
                }
              />
            )}
          </div>

          {error && (
            <div className="flex items-center gap-2 p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
              <AlertCircle className="w-4 h-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          {/* Latest Attempt Verdict */}
          {latestAttempt && (
            <div
              className={`rounded-2xl border p-5 space-y-3 ${
                latestAttempt.is_correct
                  ? "border-emerald-200 dark:border-emerald-800 bg-emerald-50/60 dark:bg-emerald-950/30"
                  : "border-rose-200 dark:border-rose-800 bg-rose-50/50 dark:bg-rose-950/30"
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span
                    className={`px-2.5 py-0.5 rounded-full text-xs font-bold ${
                      latestAttempt.is_correct
                        ? "bg-emerald-600 text-white"
                        : "bg-rose-600 text-white"
                    }`}
                  >
                    {latestAttempt.verdict ||
                      (latestAttempt.is_correct ? "CORRECT" : "INCORRECT")}
                  </span>
                  <span className="text-xs font-medium text-slate-600 dark:text-slate-300">
                    Score: {Math.round(latestAttempt.score * 100)}%
                  </span>
                </div>
                <span className="text-xs text-slate-500 dark:text-slate-400 font-mono">
                  {latestAttempt.grader_model} · ${latestAttempt.total_cost_usd.toFixed(4)} ·{" "}
                  {latestAttempt.latency_ms}ms
                </span>
              </div>

              {latestAttempt.error_location && (
                <div className="text-xs font-medium text-rose-700 dark:text-rose-300">
                  Error location: {latestAttempt.error_location}
                </div>
              )}

              <div className="text-sm text-slate-800 dark:text-slate-200">
                <MathRenderer content={latestAttempt.feedback_markdown} />
              </div>

              {latestAttempt.socratic_hint && (
                <div className="rounded-lg border border-amber-200 dark:border-amber-800 bg-amber-50/80 dark:bg-amber-950/40 p-3 text-xs text-amber-900 dark:text-amber-200">
                  <strong>Hint: </strong>
                  <MathRenderer content={latestAttempt.socratic_hint} className="inline" />
                </div>
              )}

              {latestAttempt.failed_kc_ids && latestAttempt.failed_kc_ids.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5 pt-1">
                  <span className="text-xs text-slate-500 dark:text-slate-400">
                    Pinpointed KCs:
                  </span>
                  {latestAttempt.failed_kc_ids.map((slug) => (
                    <span
                      key={slug}
                      className="px-2 py-0.5 rounded bg-rose-100 dark:bg-rose-900/60 text-rose-800 dark:text-rose-200 text-xs font-mono"
                    >
                      {slug}
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* 3-Attempt Socratic Hint Gate + Discrete Step Reveal */}
          <HintStepper
            problemId={problem.id}
            failedAttempts={problem.failed_attempts_current}
            hintGateUnlocked={problem.hint_gate_unlocked}
            hintTiersUnlocked={problem.hint_tiers_unlocked}
            revealedSteps={problem.revealed_steps || []}
            onUpdated={loadProblem}
            onSolutionRevealed={(sol) => {
              setRevealedSolution(sol);
              loadProblem();
            }}
          />

          {/* Full Reference Solution (when conquered or revealed) */}
          {unlockedSolution && (
            <div className="rounded-2xl border border-emerald-200 dark:border-emerald-800 bg-white dark:bg-slate-900 p-5 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-sm font-bold text-emerald-700 dark:text-emerald-300">
                  <Eye className="w-4 h-4" />
                  Verified Reference Solution
                </span>
                <span className="text-xs font-mono text-slate-500 dark:text-slate-400">
                  {unlockedSolution.model_used}
                </span>
              </div>
              <MathRenderer content={unlockedSolution.solution_markdown} className="text-sm" />
              {unlockedSolution.final_answer && (
                <div className="px-3 py-2 rounded-lg bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 text-sm">
                  <strong className="mr-1.5">Final Answer:</strong>
                  <MathRenderer content={unlockedSolution.final_answer} className="inline" />
                </div>
              )}
            </div>
          )}

          {/* Stuck on Hard -> Related Easy Problems Drawer */}
          {(problem.difficulty_tier !== "easy" ||
            problem.failed_attempts_current >= 3 ||
            selectedKcFilter !== null) && (
            <StuckEasyDrawer
              courseId={courseId}
              problemId={problem.id}
              failedKcIds={activeFailedKcs}
              highlighted={
                problem.failed_attempts_current >= 3 || selectedKcFilter !== null
              }
            />
          )}

          {/* Bottom Previous / Next Problem Navigation */}
          <div className="flex items-center justify-between pt-2">
            {problem.prev_problem_id ? (
              <Link
                href={`/courses/${courseId}/problems/${problem.prev_problem_id}`}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-sm font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800"
              >
                <ArrowLeft className="w-4 h-4" />
                Previous problem
              </Link>
            ) : (
              <span />
            )}

            {problem.next_problem_id ? (
              <Link
                href={`/courses/${courseId}/problems/${problem.next_problem_id}`}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-sm font-semibold bg-slate-900 dark:bg-slate-100 text-white dark:text-slate-900 hover:opacity-90"
              >
                Next problem
                <ArrowRight className="w-4 h-4" />
              </Link>
            ) : (
              <Link
                href={`/courses/${courseId}`}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-sm font-medium border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200"
              >
                Back to Course Accordion
              </Link>
            )}
          </div>
        </div>

        {/* Right Context Sidebar */}
        <div className="lg:col-span-4 lg:sticky lg:top-20">
          <ReadingSidebar
            keyWords={problem.key_words}
            assignedReadings={problem.assigned_readings}
            onFilterKc={(slug) =>
              setSelectedKcFilter((prev) => (prev === slug ? null : slug))
            }
          />
        </div>
      </div>
    </div>
  );
}
