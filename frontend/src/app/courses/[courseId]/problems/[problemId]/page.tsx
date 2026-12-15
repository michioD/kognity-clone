"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  Camera, BookOpen, Grid2X2, List, Target, Type,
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
import { exerciseTitle, TypstSheet } from "@/components/TypstSheet";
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

function tierTextColor(tier: string): string {
  if (tier === "easy") return "text-emerald-700 dark:text-emerald-400";
  if (tier === "medium") return "text-amber-700 dark:text-amber-400";
  return "text-rose-700 dark:text-rose-400";
}

function capitalizeTier(tier: string): string {
  return tier.charAt(0).toUpperCase() + tier.slice(1);
}

function extractStreamingJsonField(raw: string, field: string): string {
  const key = `"${field}"`;
  const idx = raw.indexOf(key);
  if (idx < 0) return "";
  const colon = raw.indexOf(":", idx + key.length);
  if (colon < 0) return "";
  const openQuote = raw.indexOf('"', colon + 1);
  if (openQuote < 0) return "";
  let out = "";
  for (let i = openQuote + 1; i < raw.length; i++) {
    const ch = raw[i];
    if (ch === "\\" && i + 1 < raw.length) {
      const next = raw[++i];
      if (next === "n") out += "\n";
      else if (next === "t") out += "\t";
      else if (next === '"' || next === "\\" || next === "/") out += next;
      continue;
    }
    if (ch === '"') break;
    out += ch;
  }
  return out;
}

export default function PracticeArenaPage() {
  const params = useParams<{ courseId: string; problemId: string }>();
  const courseId = Number(params.courseId);
  const problemId = Number(params.problemId);

  const { simulateDays, refreshUsage } = useAppContext();

  const [problem, setProblem] = useState<ProblemDetailOut | null>(null);
  const [subtopicProblems, setSubtopicProblems] = useState<ProblemListItem[]>([]);
  const [dailySolved, setDailySolved] = useState<number[]>([]);
  const [masteryMode, setMasteryMode] = useState(false);
  const [attempts, setAttempts] = useState<AttemptOut[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [expanded, setExpanded] = useState(false);
  const [referenceOpen, setReferenceOpen] = useState(false);
  const [inputMode, setInputMode] = useState<"text" | "photo">("text");
  const [answerText, setAnswerText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [streamFeedback, setStreamFeedback] = useState<string>("");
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
      setAttempts(hist || []);
      setActiveSeconds(prob.active_seconds || 0);
      setSubtopicProblems(prob.subtopic_problems || []);
      if (prob.subtopic_id) {
        const start = new Date(); start.setHours(0, 0, 0, 0);
        const end = new Date(start); end.setDate(end.getDate() + 1);
        const daily = await apiFetch<{ solved_problem_ids: number[] }>(`/api/subtopics/${prob.subtopic_id}/daily?start=${encodeURIComponent(start.toISOString())}&end=${encodeURIComponent(end.toISOString())}`);
        setDailySolved(daily.solved_problem_ids);
        setMasteryMode(sessionStorage.getItem("mastery-"+prob.subtopic_id)===start.toISOString());
      } else setDailySolved([]);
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
    setStreamFeedback("");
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

  // Poll quietly after problem open when backend is warming Agent 2 asynchronously
  useEffect(() => {
    if (!problem || problem.conquered || problem.reference_status === "READY") return;
    let cancelled = false;
    let polls = 0;
    const interval = setInterval(async () => {
      if (cancelled) return;
      polls += 1;
      const updated = await refreshProblemSilent();
      if (cancelled) return;
      if ((updated && updated.reference_status === "READY") || polls >= 6) {
        clearInterval(interval);
      }
    }, 2500);
    return () => {
      cancelled = true;
      clearInterval(interval);
    };
  }, [problem?.id, problem?.reference_status, problem?.conquered, refreshProblemSilent]);

  const latestAttempt = attempts[0] || null;

  const activeFailedKcs = useMemo(() => {
    if (selectedKcFilter) return [selectedKcFilter];
    if (latestAttempt && !latestAttempt.is_correct && latestAttempt.failed_kc_ids?.length) {
      return latestAttempt.failed_kc_ids;
    }
    return [];
  }, [selectedKcFilter, latestAttempt]);

  const dailyGoal = Math.min(10, subtopicProblems.length);
  const dailyComplete = dailyGoal > 0 && dailySolved.length >= dailyGoal;
  const masteryGoal = Math.min(25, subtopicProblems.length);
  const dailyPct = dailyGoal ? Math.min(100, dailySolved.length / dailyGoal * 100) : 0;
  const masteryPct = masteryGoal > dailyGoal ? Math.min(100, Math.max(0, (dailySolved.length - dailyGoal) / (masteryGoal - dailyGoal) * 100)) : 0;
  // Keep today's completed exercises visible while prioritizing reviews and mistakes.
  const ranked = [...subtopicProblems].sort((a,b) => {
    const priority = (p:ProblemListItem) => dailySolved.includes(p.id) ? 0
      : p.due_for_variant_reset || (p.failed_attempts_current && !p.conquered) ? 1
      : p.conquered ? 3 : 2;
    return priority(a)-priority(b) || a.id-b.id;
  });
  const dailySet = ranked.slice(0,10);
  if (!dailySet.some(p => p.id===problemId)) {
    const current = ranked.find(p=>p.id===problemId);
    if (current) dailySet.push(current);
  }
  const shownProblems = (dailyComplete && masteryMode ? [...subtopicProblems] : dailySet).sort((a,b)=>a.id-b.id);
  const currentIndex = shownProblems.findIndex(p=>p.id===problemId);
  const previous = shownProblems[currentIndex-1]?.id;
  const next = shownProblems[currentIndex+1]?.id;
  const handleSubmitText = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!problem || !answerText.trim()) return;
    setSubmitting(true);
    setError(null);
    setStreamFeedback("");
    setRunningStage(problem.reference_status === "READY" ? "agent1" : "agent2");
    try {
      const res = await fetch("/api/grading/submit/stream", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          problem_id: problem.id,
          user_answer_text: answerText.trim(),
          active_seconds: activeSeconds,
        }),
      });
      if (!res.ok || !res.body) {
        const text = await res.text().catch(() => "");
        throw new Error(text || `Grading failed (${res.status})`);
      }

      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";
      let rawJsonStream = "";
      let finalAttempt: AttemptOut | null = null;

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const lines = buf.split("\n");
        buf = lines.pop() ?? "";
        for (const line of lines) {
          if (!line.startsWith("data: ")) continue;
          const payloadRaw = line.slice(6).trim();
          if (!payloadRaw) continue;
          let evt: { event?: string; stage?: string; text?: string; attempt?: AttemptOut; detail?: string };
          try {
            evt = JSON.parse(payloadRaw);
          } catch {
            continue;
          }
          if (evt.event === "stage") {
            if (evt.stage === "agent2") setRunningStage("agent2");
            else if (evt.stage === "agent1") setRunningStage("agent1");
          } else if (evt.event === "delta" && evt.text) {
            rawJsonStream += evt.text;
            const fbPreview = extractStreamingJsonField(rawJsonStream, "feedback_markdown");
            if (fbPreview) setStreamFeedback(fbPreview);
          } else if (evt.event === "error") {
            throw new Error(evt.detail || "Grading failed");
          } else if (evt.event === "done" && evt.attempt) {
            finalAttempt = evt.attempt;
          }
        }
      }

      if (!finalAttempt) {
        throw new Error("Grading stream ended without a verdict.");
      }

      setAttempts((prev) => [finalAttempt, ...prev]);
      setStreamFeedback("");
      if (finalAttempt.is_correct) {
        setDailySolved((prev) => (prev.includes(problem.id) ? prev : [...prev, problem.id]));
      }
      await Promise.all([refreshProblemSilent(), refreshUsage()]);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Grading failed");
      setStreamFeedback("");
    } finally {
      setSubmitting(false);
      setRunningStage("idle");
    }
  };

  const handlePhotoGraded = async (attempt: AttemptOut) => {
    setAttempts((prev) => [attempt, ...prev]);
    setRunningStage("idle");
    if (attempt.is_correct && problem) {
      setDailySolved((prev) => (prev.includes(problem.id) ? prev : [...prev, problem.id]));
    }
    await Promise.all([refreshProblemSilent(), refreshUsage()]);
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
      setSubtopicProblems(updated.subtopic_problems || []);
      setActiveSeconds(0);
      lastActivityRef.current = Date.now();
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
    <div className="space-y-5">
      <nav className="crumbs" aria-label="Breadcrumb">
        <Link href="/" className="max-sm:hidden">Courses</Link>
        <ChevronRight className="max-sm:hidden" size={15}/>
        <Link href={`/courses/${courseId}`}>{problem.course_code || problem.course_title}</Link>
        <ChevronRight size={15}/>
        <span>{problem.subtopic_title || problem.topic_title || "Practice"}</span>
      </nav>

      <div className="practice">
        {subtopicProblems.length > 0 && (
          <aside className="panel practice-set">
            <div className="flex items-center justify-between gap-2">
              <h2 className="flex items-center gap-2 font-semibold"><Target size={19} className="text-[var(--accent)]"/> Daily practice</h2>
              <span className="text-xs font-medium text-[var(--muted)]">{Math.min(dailySolved.length,dailyGoal)} / {dailyGoal} today</span>
            </div>
            <div className="relative my-4 h-2 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden" role="progressbar" aria-label="Daily practice" aria-valuenow={Math.round(dailyPct)} aria-valuemin={0} aria-valuemax={100}>
              <div className="h-full bg-emerald-500" style={{width: `${dailyPct}%`}} />
              {dailyComplete && masteryMode && <div className="absolute inset-y-0 left-0 gold-fill" style={{width: `${masteryPct}%`}} />}
            </div>
            {dailyComplete && masteryGoal > dailyGoal && <button type="button" className="mb-3 text-xs text-amber-700 dark:text-amber-300 font-semibold" onClick={() => {
              const day = new Date(); day.setHours(0,0,0,0);
              sessionStorage.setItem("mastery-"+problem.subtopic_id, masteryMode ? "" : day.toISOString());
              setMasteryMode(!masteryMode);
            }}>{masteryMode ? `Mastery ${Math.round(masteryPct)}% · ${masteryPct===100?"Diminishing returns · ":""}Show daily set` : "✦ Go for mastery"}</button>}
            <div className={expanded ? "exercise-list" : "exercise-grid"}>
              {shownProblems.map((p, idx) => {
                const done = dailySolved.includes(p.id);
                const label = `${idx + 1}. ${p.title} · ${capitalizeTier(p.difficulty_tier)} · ${p.estimated_minutes} min${done ? " · Solved today" : p.due_for_variant_reset ? " · Due for review" : ""}`;
                return (
                  <Link key={p.id} href={`/courses/${courseId}/problems/${p.id}`}
                    title={label} aria-label={label} aria-current={p.id === problem.id ? "step" : undefined}
                    className={done ? "done" : ""}>
                    {idx + 1}
                    {expanded && <span className="min-w-0 flex-1 text-left">
                      <span className="block truncate">{p.title}</span>
                      <span className={tierTextColor(p.difficulty_tier)}>{capitalizeTier(p.difficulty_tier)} · {p.estimated_minutes} min</span>
                    </span>}
                    {done ? <CheckCircle2 size={15}/> : p.due_for_variant_reset && <RefreshCw size={13}/>}
                  </Link>
                );
              })}
            </div>
            <button type="button" className="text-action mt-4" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
              {expanded ? <Grid2X2 size={15}/> : <List size={16}/>}{expanded ? "Show numbers" : "Show exercise titles"}
            </button>
          </aside>
        )}

        <div className="practice-main space-y-4">
          <section className="panel statement">
            <div className="flex flex-wrap items-center gap-3">
              {currentIndex >= 0 && <span className="font-semibold text-sm text-[var(--accent)]">Exercise {currentIndex+1} of {shownProblems.length}</span>}
              <span className={`rounded-full border px-2.5 py-0.5 text-xs font-medium ${tierBadgeStyle(problem.difficulty_tier)}`}>
                {capitalizeTier(problem.difficulty_tier)} · ~{problem.estimated_minutes} min
              </span>
              <span className="ml-auto flex items-center gap-1.5 text-sm text-[var(--muted)] tabular-nums" title="Study timer pauses when you leave the tab or after two minutes of inactivity">
                {isPaused ? <Pause size={15}/> : <Clock size={15}/>}{formatMmSs(activeSeconds)}
              </span>
            </div>
            <h1 className="mt-4 mb-3 text-[23px] font-semibold tracking-tight">{exerciseTitle(problem.title)}</h1>
            {problem.review_mode === "setup_only" && <p className="notice">For this review, submit only the setup or first equations.</p>}
            {problem.ocr_status === "pending" && <p className="flex items-center gap-2 text-sm"><Loader2 size={16} className="animate-spin"/>Transcribing exercise…</p>}
            {problem.active_variant_index ? <MathRenderer content={problem.problem_markdown}/> :
              <TypstSheet key={problem.id} original={problem.crop_image_url} endpoint={`/api/problems/${problem.id}/typst`} label={exerciseTitle(problem.title)}
                onEmpty={<MathRenderer content={problem.problem_markdown} />} />}
            <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--line)] pt-4">
              {problem.subtopic_id && <button type="button" className="text-action" aria-expanded={referenceOpen} onClick={() => setReferenceOpen(!referenceOpen)}>
                <BookOpen size={16}/> Reference sheet <ChevronDown size={14} className={referenceOpen ? "rotate-180" : ""}/>
              </button>}
              <button type="button" className="text-action ml-auto" onClick={handleNewVariant} disabled={variantBusy || submitting}>
                {variantBusy ? <Loader2 className="animate-spin" size={15}/> : <RefreshCw size={15}/>} reroll?
              </button>
            </div>
            {problem.subtopic_id && referenceOpen && <div className="mt-4">
              <TypstSheet endpoint={`/api/subtopics/${problem.subtopic_id}/reference`} label="reference sheet" />
            </div>}
          </section>

          <section className="panel answer space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="font-semibold text-lg tracking-tight">Your answer</h2>
              <div className="switcher" role="group" aria-label="Answer format">
                <button aria-pressed={inputMode === "text"} onClick={() => setInputMode("text")}><Type size={15}/> Text</button>
                <button aria-pressed={inputMode === "photo"} onClick={() => { setInputMode("photo"); triggerPrefetch(); }}><Camera size={16}/> Photo</button>
              </div>
            </div>
            <form hidden={inputMode !== "text"} onSubmit={handleSubmitText} className="space-y-3">
              <label className="field">
                <textarea aria-label="Your answer" rows={4} value={answerText}
                  onChange={event => {
                    setAnswerText(event.target.value);
                    if (event.target.value.length >= 3) triggerPrefetch();
                  }}
                  placeholder={problem.has_deterministic_grader ? "Enter a number, bit string, or expression…" : "Write your answer and show your steps…"}
                />
              </label>
              {answerText.includes("$") && <div className="rounded-lg bg-[var(--subtle)] p-3"><MathRenderer content={answerText} /></div>}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs text-[var(--muted)]">Use $…$ for LaTeX</span>
                <button type="submit" className="btn primary" disabled={submitting || variantBusy || !answerText.trim()}>
                  {submitting ? <Loader2 className="animate-spin" size={16}/> : <Send size={16}/>}
                  {submitting
                    ? runningStage === "agent2"
                      ? "Solving reference…"
                      : "Grading…"
                    : "Submit answer"}
                </button>
              </div>
            </form>
            <div hidden={inputMode !== "photo"}>
              <DiagramUploader key={problem.active_variant_index} problemId={problem.id} activeSeconds={activeSeconds}
                onGraded={handlePhotoGraded} onStageChange={setRunningStage} />
            </div>
          </section>

        {submitting && (
          <div
            role="status"
            className="rounded-2xl border border-indigo-200 dark:border-indigo-800/80 bg-indigo-50/40 dark:bg-indigo-950/20 p-4 space-y-2 text-sm"
          >
            <div className="flex items-center gap-2 text-xs font-semibold text-indigo-700 dark:text-indigo-300">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              <span>
                {runningStage === "agent2"
                  ? "Preparing verified reference solution…"
                  : "Grading against reference solution…"}
              </span>
            </div>
            {streamFeedback && (
              <div className="text-slate-800 dark:text-slate-200">
                <MathRenderer content={streamFeedback} />
              </div>
            )}
          </div>
        )}

        {error && (
          <div role="alert" className="notice error">
            <AlertCircle className="w-4 h-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {/* Latest Grading Feedback */}
        {latestAttempt && (
          <div
            role="status" className={`rounded-2xl border p-5 space-y-2 ${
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
          onSolutionRevealed={setRevealedSolution}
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
            className="text-action"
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

          <nav aria-label="Practice navigation" className="flex items-center justify-between gap-2">
            {previous ? (
              <Link href={`/courses/${courseId}/problems/${previous}`} className="btn"><ArrowLeft size={16}/> Previous</Link>
            ) : <span/>}
            {next ? (
              <Link href={`/courses/${courseId}/problems/${next}`} className="btn primary">Next exercise <ArrowRight size={16}/></Link>
            ) : <Link href={`/courses/${courseId}`} className="btn">Back to course</Link>}
          </nav>
        </div>

        <ReadingSidebar keyWords={problem.key_words || []} assignedReadings={problem.assigned_readings || []}
          selected={selectedKcFilter} onFilterKc={slug => setSelectedKcFilter(prev => prev === slug ? null : slug)} />
      </div>
    </div>
  );
}
