"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  Camera,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Loader2,
  Pause,
  RefreshCw,
  Send,
} from "lucide-react";
import {
  apiFetch,
  AttemptOut,
  ProblemDetailOut,
  ProblemListItem,
} from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { MathRenderer } from "@/components/MathRenderer";
import { ReadingSidebar } from "@/components/ReadingSidebar";
import { HintStepper } from "@/components/HintStepper";
import { StuckEasyDrawer } from "@/components/StuckEasyDrawer";
import { DiagramUploader } from "@/components/DiagramUploader";
import { PipelineStatus } from "@/components/PipelineStatus";
import { StrengthBar } from "@/components/StrengthBar";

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

function tierTextColor(tier: string): string {
  if (tier === "easy") return "text-emerald-700 dark:text-emerald-400";
  if (tier === "medium") return "text-amber-700 dark:text-amber-400";
  return "text-rose-700 dark:text-rose-400";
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
  const [subtopicProblems, setSubtopicProblems] = useState<ProblemListItem[]>([]);
  const [attempts, setAttempts] = useState<AttemptOut[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [inputMode, setInputMode] = useState<"text" | "photo">("text");
  const [answerText, setAnswerText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [variantBusy, setVariantBusy] = useState(false);
  const [showPipeline, setShowPipeline] = useState(false);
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
      setSubtopicProblems(prob.subtopic_problems || []);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Failed to load problem");
    } finally {
      setLoading(false);
    }
  }, [problemId, simulateDays]);

  const refreshProblemSilent = useCallback(async () => {
    if (!problemId || Number.isNaN(problemId)) return null;
    try {
      const prob = await apiFetch<ProblemDetailOut>(
        `/api/problems/${problemId}?lazy_ocr=false&simulate_days=${simulateDays}`
      );
      setProblem(prob);
      setSubtopicProblems(prob.subtopic_problems || []);
      return prob;
    } catch {
      return null;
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
      await Promise.all([refreshProblemSilent(), refreshUsage()]);
    } catch {
      // silent background prefetch failure; submit will still trigger Agent 2
    } finally {
      setRunningStage("idle");
    }
  }, [problem, refreshProblemSilent, refreshUsage]);

  // Silent background polling while async local OCR finishes on pending crop
  useEffect(() => {
    if (!problem || problem.ocr_status !== "pending") return;
    let cancelled = false;
    let attemptsCount = 0;
    const interval = setInterval(async () => {
      if (cancelled) return;
      attemptsCount += 1;
      const updated = await refreshProblemSilent();
      if (cancelled) return;
      if ((updated && updated.ocr_status !== "pending") || attemptsCount >= 15) {
        clearInterval(interval);
      }
    }, 2000);
    return () => {
      cancelled = true;
      clearInterval(interval);
    };
  }, [problem?.id, problem?.ocr_status, refreshProblemSilent]);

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

  const { subtopicMasteryPct, subtopicSolvedCount } = useMemo(() => {
    if (!subtopicProblems.length) return { subtopicMasteryPct: 0, subtopicSolvedCount: 0 };
    let totalW = 0;
    let weightedSum = 0;
    let solved = 0;
    let anyEasy = false;
    let anyMed = false;
    let anyHard = false;
    for (const p of subtopicProblems) {
      const w = p.difficulty_tier === "hard" ? 4 : p.difficulty_tier === "medium" ? 2 : 1;
      totalW += w;
      weightedSum += w * (p.live_mastery || 0);
      if (p.conquered) {
        solved += 1;
        if (p.difficulty_tier === "hard") anyHard = true;
        else if (p.difficulty_tier === "medium") anyMed = true;
        else anyEasy = true;
      }
    }
    const rawPct = totalW > 0 ? (weightedSum / totalW) * 100 : 0;
    const cap = anyHard ? 100 : anyMed ? 75 : anyEasy ? 40 : 100;
    return {
      subtopicMasteryPct: Math.min(cap, rawPct),
      subtopicSolvedCount: solved,
    };
  }, [subtopicProblems]);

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
        Loading problem...
      </div>
    );
  }

  if (!problem) {
    return (
      <div className="space-y-4">
        <Link
          href={`/courses/${courseId}`}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
        >
          <ArrowLeft className="w-3.5 h-3.5" />
          Back to course
        </Link>
        <div className="p-4 rounded-lg bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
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
    <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
      {/* LEFT SIDEBAR: Back to course + Subtopic title + Numbered problem list */}
      <aside className="lg:col-span-3 lg:sticky lg:top-16 space-y-3">
        <Link
          href={`/courses/${courseId}`}
          className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-slate-400 dark:hover:border-slate-600 px-3 py-2 text-xs font-medium text-slate-700 dark:text-slate-200 transition-colors"
        >
          <ArrowLeft className="w-3.5 h-3.5" />
          Back to {problem.course_code}
        </Link>

        {subtopicProblems.length > 0 && (
          <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 px-3 py-2.5 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
              <span>Subtopic progress</span>
              <span className="font-mono">
                {subtopicSolvedCount}/{subtopicProblems.length}
              </span>
            </div>
            <StrengthBar masteryPct={subtopicMasteryPct} compact />
          </div>
        )}

        <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-3 space-y-2.5">
          <div className="px-1.5 py-1 text-xs font-semibold text-slate-900 dark:text-slate-100 border-b border-slate-100 dark:border-slate-800">
            {problem.subtopic_title || "Problems"}
          </div>

          <div className="space-y-1">
            {subtopicProblems.map((p, idx) => {
              const isCurrent = p.id === problem.id;
              return (
                <Link
                  key={p.id}
                  href={`/courses/${courseId}/problems/${p.id}`}
                  className={`flex items-start justify-between gap-2 rounded-md px-2.5 py-2 text-xs transition-colors ${
                    isCurrent
                      ? "bg-slate-100 dark:bg-slate-800 text-slate-900 dark:text-slate-100 font-semibold border border-slate-300 dark:border-slate-600"
                      : "text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800/60 border border-transparent"
                  }`}
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="truncate">
                      {idx + 1}. {p.title}
                    </div>
                    <div className={`font-mono text-[10px] ${tierTextColor(p.difficulty_tier)}`}>
                      {capitalizeTier(p.difficulty_tier)} · ~{p.estimated_minutes}m
                    </div>
                  </div>
                  <div className="shrink-0 pt-0.5">
                    {p.conquered && (
                      <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
                    )}
                    {!p.conquered && p.status_label === "Due for Variant Reset" && (
                      <RefreshCw className="h-3.5 w-3.5 text-amber-500" />
                    )}
                  </div>
                </Link>
              );
            })}
          </div>
        </div>
      </aside>

      {/* CENTER COLUMN: Problem, Answer Composer, Hint Gate, Prev/Next */}
      <div className="lg:col-span-6 space-y-4">
        {/* Compact Status Row */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span
            className={`px-2.5 py-0.5 rounded-full text-xs font-medium border ${tierBadgeStyle(
              problem.difficulty_tier
            )}`}
            title="Conceptual complexity tier decoupled from clock time"
          >
            {capitalizeTier(problem.difficulty_tier)} · ~{problem.estimated_minutes}m
          </span>

          <div className="flex items-center gap-2">
            <span
              className={`inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-mono border ${
                isPaused
                  ? "bg-amber-50 dark:bg-amber-950/50 text-amber-700 dark:text-amber-300 border-amber-200 dark:border-amber-800"
                  : "bg-slate-50 dark:bg-slate-900 text-slate-600 dark:text-slate-300 border-slate-200 dark:border-slate-700"
              }`}
              title="Active study stopwatch (auto-pauses on tab blur or 2m idle)"
            >
              {isPaused ? <Pause className="w-3 h-3" /> : <Clock className="w-3 h-3" />}
              {formatMmSs(activeSeconds)}
            </span>

            <button
              type="button"
              onClick={handleNewVariant}
              disabled={variantBusy}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60"
            >
              {variantBusy ? (
                <Loader2 className="w-3 h-3 animate-spin" />
              ) : (
                <RefreshCw className="w-3 h-3" />
              )}
              new try?
            </button>
          </div>
        </div>

        {/* Conditional Setup-Only Review Banner */}
        {problem.review_mode === "setup_only" && (
          <div className="px-3.5 py-2 rounded-lg bg-slate-100 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-300">
            <strong>Setup-Only Review:</strong> Submit the problem formulation / first-step equations to restore retention.
          </div>
        )}

        {/* Problem Statement Card */}
        <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 space-y-4">
          <h1 className="text-base font-bold text-slate-900 dark:text-slate-100">
            {problem.title}
          </h1>

          {problem.ocr_status === "pending" && (
            <div className="inline-flex items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              <span>Transcribing image with local OCR...</span>
            </div>
          )}

          <div className="text-sm text-slate-800 dark:text-slate-200">
            <MathRenderer content={problem.problem_markdown} />
          </div>

          {problem.crop_image_url &&
            !problem.problem_markdown.includes(problem.crop_image_url) && (
              <div>
                <img
                  src={problem.crop_image_url}
                  alt={problem.title}
                  className="max-h-96 rounded border border-slate-200 dark:border-slate-700 bg-white"
                />
              </div>
            )}
        </div>

        {/* Answer Composer */}
        <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-4 space-y-3">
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
                    ? "Your answer (number, hex/bitstring, or expression)..."
                    : "Write your answer or derivation (supports $...$ LaTeX)..."
                }
                className="w-full px-3 py-2 rounded-md border border-slate-200 dark:border-slate-700 bg-slate-50/70 dark:bg-slate-950 text-sm text-slate-900 dark:text-slate-100 font-mono focus:outline-none focus:ring-1 focus:ring-slate-400"
              />

              {answerText.includes("$") && (
                <div className="rounded border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 p-2.5 text-sm">
                  <MathRenderer content={answerText} />
                </div>
              )}

              <div className="flex items-center justify-between gap-3">
                <button
                  type="button"
                  onClick={() => {
                    setInputMode("photo");
                    triggerPrefetch();
                  }}
                  className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200"
                >
                  <Camera className="w-3.5 h-3.5" />
                  Upload handwritten photo
                </button>

                <button
                  type="submit"
                  disabled={submitting || !answerText.trim()}
                  className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-md text-xs font-semibold bg-slate-900 hover:bg-slate-800 disabled:opacity-50 text-white dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-slate-200 transition-colors"
                >
                  {submitting ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Send className="w-3.5 h-3.5" />
                  )}
                  Submit
                </button>
              </div>
            </form>
          ) : (
            <div className="space-y-3">
              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={() => setInputMode("text")}
                  className="text-xs text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200"
                >
                  Switch to text input
                </button>
              </div>
              <DiagramUploader
                problemId={problem.id}
                activeSeconds={activeSeconds}
                onGraded={handlePhotoGraded}
                onStageChange={(st) =>
                  setRunningStage(st === "idle" ? "idle" : st)
                }
              />
            </div>
          )}
        </div>

        {error && (
          <div className="flex items-center gap-2 p-3 rounded-lg bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-xs text-rose-700 dark:text-rose-300">
            <AlertCircle className="w-4 h-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {/* Latest Grading Feedback */}
        {latestAttempt && (
          <div
            className={`rounded-lg border p-4 space-y-2 ${
              latestAttempt.is_correct
                ? "border-emerald-200 dark:border-emerald-800 bg-emerald-50/50 dark:bg-emerald-950/25"
                : "border-rose-200 dark:border-rose-800 bg-rose-50/50 dark:bg-rose-950/25"
            }`}
          >
            <div className="flex items-center justify-between gap-2 text-xs">
              <span
                className={`font-bold ${
                  latestAttempt.is_correct
                    ? "text-emerald-700 dark:text-emerald-400"
                    : "text-rose-700 dark:text-rose-400"
                }`}
              >
                {latestAttempt.verdict ||
                  (latestAttempt.is_correct ? "CORRECT" : "INCORRECT")}{" "}
                ({Math.round(latestAttempt.score * 100)}%)
              </span>
              {latestAttempt.error_location && (
                <span className="text-rose-600 dark:text-rose-300">
                  {latestAttempt.error_location}
                </span>
              )}
            </div>

            <div className="text-sm text-slate-800 dark:text-slate-200">
              <MathRenderer content={latestAttempt.feedback_markdown} />
            </div>

            {latestAttempt.socratic_hint && (
              <div className="rounded border border-amber-200 dark:border-amber-800 bg-amber-50/70 dark:bg-amber-950/30 p-2.5 text-xs text-amber-900 dark:text-amber-200">
                <strong>Hint: </strong>
                <MathRenderer content={latestAttempt.socratic_hint} className="inline" />
              </div>
            )}
          </div>
        )}

        {/* Pre-Generated Solution / 3-Attempt Socratic Hint Gate */}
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
          <div className="rounded-lg border border-emerald-200 dark:border-emerald-800 bg-white dark:bg-slate-900 p-4 space-y-2.5">
            <div className="text-xs font-bold text-emerald-700 dark:text-emerald-400">
              Reference Solution
            </div>
            <MathRenderer content={unlockedSolution.solution_markdown} className="text-sm" />
            {unlockedSolution.final_answer && (
              <div className="px-3 py-2 rounded bg-emerald-50/70 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-800 text-xs">
                <strong className="mr-1.5">Final Answer:</strong>
                <MathRenderer content={unlockedSolution.final_answer} className="inline" />
              </div>
            )}
          </div>
        )}

        {/* Collapsible Stuck -> Related Easy Problems Drawer */}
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

        {/* Collapsible Pipeline Details (closed by default) */}
        <div>
          <button
            type="button"
            onClick={() => setShowPipeline((v) => !v)}
            className="inline-flex items-center gap-1 text-[11px] font-medium text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300"
          >
            {showPipeline ? (
              <ChevronDown className="w-3 h-3" />
            ) : (
              <ChevronRight className="w-3 h-3" />
            )}
            Pipeline details
          </button>
          {showPipeline && (
            <div className="mt-2">
              <PipelineStatus
                trace={latestAttempt?.pipeline_trace || []}
                runningStage={runningStage}
                agent2Status={problem.reference_status}
                agent2SympyVerified={problem.reference_sympy_verified}
              />
            </div>
          )}
        </div>

        {/* Bottom Previous / Next Problem Navigation */}
        <div className="flex items-center justify-between pt-2">
          {problem.prev_problem_id ? (
            <Link
              href={`/courses/${courseId}/problems/${problem.prev_problem_id}`}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
              Previous problem
            </Link>
          ) : (
            <span />
          )}

          {problem.next_problem_id ? (
            <Link
              href={`/courses/${courseId}/problems/${problem.next_problem_id}`}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-md text-xs font-semibold bg-slate-900 dark:bg-slate-100 text-white dark:text-slate-900 hover:opacity-90"
            >
              Next problem
              <ArrowRight className="w-3.5 h-3.5" />
            </Link>
          ) : (
            <Link
              href={`/courses/${courseId}`}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200"
            >
              Back to Course
            </Link>
          )}
        </div>
      </div>

      {/* RIGHT SIDEBAR: Key Words & Assigned Reading */}
      <div className="lg:col-span-3 lg:sticky lg:top-16">
        <ReadingSidebar
          keyWords={problem.key_words}
          assignedReadings={problem.assigned_readings}
          onFilterKc={(slug) =>
            setSelectedKcFilter((prev) => (prev === slug ? null : slug))
          }
        />
      </div>
    </div>
  );
}
