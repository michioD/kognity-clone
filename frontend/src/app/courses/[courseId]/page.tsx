"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  ArrowLeft, ArrowRight, ChevronRight, Layers, Clock3,
  BookOpen,
  CheckCircle2,
  Cpu,
  Loader2,
  PlusCircle,
  Scissors,
  Sparkles,
  Upload,
  Wrench,
  Zap,
} from "lucide-react";
import { apiFetch, CourseAccordionDetail, SubtopicSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";
import { CourseArt, courseTitle, studyTime, subject } from "@/components/CourseArt";
import { TopicAccordion, nextExercise } from "@/components/TopicAccordion";
import { PdfSnipper } from "@/components/PdfSnipper";
import { CourseUploadModal } from "@/components/CourseUploadModal";

type Review = {id:number; question:{Title:string; Text:string; Tier:string; Existing:number; Parent:number; NewTopic:string; NewSubtopic:string; BeforeTopic:number; BeforeSubtopic:number; Crop:string}};

export default function CourseAccordionPage() {
  const params = useParams<{ courseId: string }>();
  const courseId = Number(params.courseId);
  const { simulateDays, syncVersion, refreshUsage } = useAppContext();

  const [reviews,setReviews] = useState<Review[]>([]);
  const [course, setCourse] = useState<CourseAccordionDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);

  const [showTools, setShowTools] = useState(false);
  const [showSnipper, setShowSnipper] = useState(false);
  const [selectedDocId, setSelectedDocId] = useState<number | null>(null);
  const [showManualForm, setShowManualForm] = useState(false);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [uploadTopicId, setUploadTopicId] = useState<number | null>(null);
  const [showNotation, setShowNotation] = useState(false);

  // Manual intake form state
  const [manualTitle, setManualTitle] = useState("");
  const [manualSubtopicId, setManualSubtopicId] = useState<number | "">("");
  const [manualTier, setManualTier] = useState<"easy" | "medium" | "hard">("medium");
  const [manualMinutes, setManualMinutes] = useState<number>(10);
  const [manualNotation, setManualNotation] = useState("");
  const [manualMarkdown, setManualMarkdown] = useState("");
  const [manualCanonical, setManualCanonical] = useState("");

  const loadCourse = useCallback(async () => {
    if (!courseId || Number.isNaN(courseId)) return;
    setLoading(true);
    setError(null);
    try {
      const data = await apiFetch<CourseAccordionDetail>(
        `/api/courses/${courseId}?simulate_days=${simulateDays}`
      );
      setCourse({ ...data, topics: (data.topics || []).map(topic => ({
        ...topic, subtopics: (topic.subtopics || []).map(sub => ({ ...sub, problems: sub.problems || [] }))
      })) });
      setReviews(await apiFetch<Review[]>(`/api/courses/${courseId}/review`) || []);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Failed to load course");
    } finally {
      setLoading(false);
    }
  }, [courseId, simulateDays]);

  useEffect(() => {
    loadCourse();
  }, [loadCourse, syncVersion]);

  const pdfDocs = useMemo(
    () => (course?.documents || []).filter((d) => d.file_type.toLowerCase() === "pdf"),
    [course]
  );

  const allSubtopics = useMemo<SubtopicSummary[]>(
    () => (course?.topics || []).flatMap((t) => t.subtopics || []),
    [course]
  );

  useEffect(() => {
    if (pdfDocs.length > 0 && selectedDocId === null) {
      setSelectedDocId(pdfDocs[0].id);
    }
  }, [pdfDocs, selectedDocId]);

  useEffect(() => {
    if (allSubtopics.length > 0 && manualSubtopicId === "") {
      setManualSubtopicId(allSubtopics[0].id);
    }
  }, [allSubtopics, manualSubtopicId]);

  const selectedPdf = pdfDocs.find((d) => d.id === selectedDocId) || pdfDocs[0] || null;

  const handleCalibrateBatch = async () => {
    if (!course) return;
    setBusyAction("calibrate");
    setActionMsg(null);
    setError(null);
    try {
      const res = await apiFetch<{
        calibrated_count: number;
        chunks_processed: number;
        total_cost_usd: number;
      }>(`/api/problems/calibrate-batch?course_id=${course.id}`, { method: "POST" });
      setActionMsg(
        `Calibrated ${res.calibrated_count} unscored problem(s) in ${res.chunks_processed} batch chunk(s) ($${res.total_cost_usd.toFixed(4)}).`
      );
      await Promise.all([loadCourse(), refreshUsage()]);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Batch calibration failed");
    } finally {
      setBusyAction(null);
    }
  };

  const handleConvertOcr = async () => {
    if (!course) return;
    setBusyAction("ocr");
    setActionMsg(null);
    setError(null);
    try {
      const res = await apiFetch<{
        processed: number;
        ocr_done: number;
        fallback_text: number;
      }>(`/api/problems/ocr/convert-bank?course_id=${course.id}&limit=25`, {
        method: "POST",
      });
      setActionMsg(
        `Local GLM-OCR processed ${res.processed} crop(s): ${res.ocr_done} converted, ${res.fallback_text} fallback.`
      );
      await loadCourse();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Local OCR conversion failed");
    } finally {
      setBusyAction(null);
    }
  };

  const handleGenerateDrills = async () => {
    if (!course) return;
    setBusyAction("drills");
    setActionMsg(null);
    setError(null);
    try {
      const created = await apiFetch<Array<{ id: number; title: string }>>(
        "/api/problems/drills/generate",
        {
          method: "POST",
          body: JSON.stringify({
            course_slug: course.slug,
            count: 3,
            seed: Math.floor(Math.random() * 100000),
          }),
        }
      );
      setActionMsg(
        created.length > 0
          ? `Generated ${created.length} parameterized drill(s) ($0.00).`
          : "No new drills added."
      );
      await loadCourse();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Drill generation failed");
    } finally {
      setBusyAction(null);
    }
  };

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!course || !manualTitle.trim() || !manualMarkdown.trim()) return;
    setBusyAction("manual");
    setError(null);
    setActionMsg(null);
    try {
      await apiFetch("/api/problems/manual", {
        method: "POST",
        body: JSON.stringify({
          course_id: course.id,
          subtopic_id: manualSubtopicId === "" ? null : Number(manualSubtopicId),
          title: manualTitle.trim(),
          problem_markdown: manualMarkdown.trim(),
          chapter_notation: manualNotation.trim(),
          difficulty_tier: manualTier,
          estimated_minutes: Math.max(1, Number(manualMinutes) || 10),
          kc_slugs: [],
          canonical_answer: manualCanonical.trim() || null,
        }),
      });
      setManualTitle("");
      setManualMarkdown("");
      setManualNotation("");
      setManualCanonical("");
      setShowManualForm(false);
      setActionMsg("Saved manual exercise to subtopic bank.");
      await loadCourse();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to save manual exercise");
    } finally {
      setBusyAction(null);
    }
  };

  if (loading && !course) {
    return (
      <div className="py-16 flex items-center justify-center gap-2 text-sm text-slate-500 dark:text-slate-400">
        <Loader2 className="w-5 h-5 animate-spin" />
        Loading course...
      </div>
    );
  }

  if (!course) {
    return (
      <div className="max-w-3xl mx-auto space-y-4">
        <Link
          href="/"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
        >
          <ArrowLeft className="w-4 h-4" />
          Courses
        </Link>
        <div className="p-4 rounded-lg bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
          {error || "Course not found."}
        </div>
      </div>
    );
  }

  const exercises = allSubtopics.flatMap(sub => sub.problems);
  const next = nextExercise(exercises);
  const started = exercises.some(p => p.conquered || p.active_seconds || p.failed_attempts_current);
  const upload = (topic: number | null) => { setUploadTopicId(topic); setUploadOpen(true); };

  return (
    <div className="mx-auto max-w-[980px] space-y-6">
      <nav className="crumbs" aria-label="Breadcrumb">
        <Link href="/">Courses</Link><ChevronRight size={15}/><span>{course.code || course.title}</span>
      </nav>
      <section data-subject={subject(course)} className="panel course-banner">
        <CourseArt course={course} />
        <div className="min-w-0 flex-1">
          {course.code && <span className="code">{course.code}</span>}
          <h1 className="mt-1 text-2xl font-semibold tracking-tight sm:text-3xl">{courseTitle(course)}</h1>
          <div className="metadata">
            <span><Layers />{course.problem_count} {course.problem_count === 1 ? "exercise" : "exercises"}</span>
            <span><Clock3 />{studyTime(course.hours_spent)} studied</span>
          </div>
          <div className="mt-5 max-w-sm space-y-1">
            <StrengthBar masteryPct={course.mastery_pct} label="Course mastery" />
            {course.quick_practice_points > 0 && <p className="text-xs text-[var(--muted)]">{course.quick_practice_points} pts from Quick Practice</p>}
          </div>
        </div>
      </section>
      <div className="flex flex-wrap gap-2.5">
        {next && <Link className="btn primary" href={`/courses/${course.id}/problems/${next.id}`}>
          {started ? "Continue practice" : "Start practice"} <ArrowRight size={17}/>
        </Link>}
        <button className={next ? "btn" : "btn primary"} onClick={() => upload(null)}><Upload size={16}/> Upload materials</button>
        <button className="btn sm:ml-auto" aria-expanded={showTools} onClick={() => setShowTools(!showTools)}>
          <Wrench size={16}/> Course tools
        </button>
      </div>

      {/* Collapsible Secondary Tools Panel (closed by default) */}
      {showTools && (
        <div className="panel flex flex-wrap gap-2 p-4">
          <button className="btn" onClick={handleCalibrateBatch} disabled={!!busyAction}>
            {busyAction === "calibrate" ? <Loader2 className="animate-spin" size={16}/> : <Sparkles size={16}/>}
            Calibrate difficulty
          </button>
          <button className="btn" onClick={handleConvertOcr} disabled={!!busyAction}>
            {busyAction === "ocr" ? <Loader2 className="animate-spin" size={16}/> : <Cpu size={16}/>}
            Convert with OCR
          </button>
          <button className="btn" onClick={handleGenerateDrills} disabled={!!busyAction}>
            {busyAction === "drills" ? <Loader2 className="animate-spin" size={16}/> : <Zap size={16}/>}
            Generate 3 drills
          </button>
          <button className="btn" aria-expanded={showManualForm} onClick={() => setShowManualForm(!showManualForm)}>
            <PlusCircle size={16}/> Paste exercise
          </button>
          <button className="btn" aria-expanded={showSnipper} onClick={() => setShowSnipper(!showSnipper)}>
            <Scissors size={16}/> PDF snipper ({pdfDocs.length})
          </button>
          {course.notation_sheet && <button className="btn" aria-expanded={showNotation} onClick={() => setShowNotation(!showNotation)}>
            <BookOpen size={16}/> Notation sheet
          </button>}
        </div>
      )}

      {actionMsg && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 text-xs text-emerald-800 dark:text-emerald-200">
          <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
          <span>{actionMsg}</span>
        </div>
      )}

      {error && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-xs text-rose-700 dark:text-rose-300">
          <AlertCircle className="w-3.5 h-3.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {showTools && showNotation && course.notation_sheet && (
        <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900/70 p-4">
          <pre className="text-xs font-mono whitespace-pre-wrap text-slate-700 dark:text-slate-300">
            {course.notation_sheet}
          </pre>
        </div>
      )}

      {/* Manual Textbook Exercise Intake */}
      {showTools && showManualForm && (
        <form
          onSubmit={handleManualSubmit}
          className="panel p-5 space-y-4"
        >
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              Paste exercise
            </h2>
            <button
              type="button"
              onClick={() => setShowManualForm(false)}
              className="text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200"
            >
              Close
            </button>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <div className="md:col-span-2">
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Exercise Title
              </label>
              <input
                type="text"
                required
                value={manualTitle}
                onChange={(e) => setManualTitle(e.target.value)}
                placeholder="e.g., Sutton & Barto Ex 3.12"
                className="w-full px-3 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              />
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Subtopic
              </label>
              <select
                value={manualSubtopicId}
                onChange={(e) => setManualSubtopicId(Number(e.target.value))}
                className="w-full px-3 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              >
                {allSubtopics.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.title}
                  </option>
                ))}
              </select>
            </div>

            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                  Tier
                </label>
                <select
                  value={manualTier}
                  onChange={(e) =>
                    setManualTier(e.target.value as "easy" | "medium" | "hard")
                  }
                  className="w-full px-2 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
                >
                  <option value="easy">Easy</option>
                  <option value="medium">Medium</option>
                  <option value="hard">Hard</option>
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                  Est. Min
                </label>
                <input
                  type="number"
                  min={1}
                  max={180}
                  value={manualMinutes}
                  onChange={(e) => setManualMinutes(Number(e.target.value))}
                  className="w-full px-2 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
                />
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Chapter Notation (optional)
              </label>
              <input
                type="text"
                value={manualNotation}
                onChange={(e) => setManualNotation(e.target.value)}
                placeholder="e.g., \\gamma \\in [0, 1), v_*(s)"
                className="w-full px-3 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Canonical Answer (optional)
              </label>
              <input
                type="text"
                value={manualCanonical}
                onChange={(e) => setManualCanonical(e.target.value)}
                placeholder="e.g., 0.75"
                className="w-full px-3 py-1.5 text-sm rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
              Problem Statement (Markdown + LaTeX)
            </label>
            <textarea
              required
              rows={4}
              value={manualMarkdown}
              onChange={(e) => setManualMarkdown(e.target.value)}
              placeholder="Paste the problem text and use $...$ or $$...$$ for LaTeX expressions..."
              className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
            />
          </div>

          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setShowManualForm(false)}
              className="px-3 py-1.5 text-xs rounded-md border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busyAction === "manual"}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 text-xs font-semibold rounded-md bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 disabled:opacity-60"
            >
              {busyAction === "manual" && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Save Exercise
            </button>
          </div>
        </form>
      )}

      {/* PDF snipper */}
      {showTools && showSnipper && (
        <div className="panel p-5 space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              PDF snipper
            </h2>
            {pdfDocs.length > 0 && (
              <select
                value={selectedPdf?.id ?? ""}
                onChange={(e) => setSelectedDocId(Number(e.target.value))}
                className="px-2.5 py-1 text-xs rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              >
                {pdfDocs.map((doc) => (
                  <option key={doc.id} value={doc.id}>
                    {doc.relative_path} ({doc.page_count}p)
                  </option>
                ))}
              </select>
            )}
          </div>

          {selectedPdf ? (
            <PdfSnipper
              doc={selectedPdf}
              subtopics={allSubtopics}
              onCropCreated={() => loadCourse()}
            />
          ) : (
            <div className="text-xs text-slate-500 dark:text-slate-400 py-3">
              No PDF files ingested for this course yet.
            </div>
          )}
        </div>
      )}

      {reviews.slice(0,1).map(({id,question:q})=>{
        const topic = (n:number) => course.topics.find(t=>t.id===n)?.title;
        const sub = (n:number) => allSubtopics.find(t=>t.id===n)?.title;
        const before = q.NewTopic ? topic(q.BeforeTopic) : sub(q.BeforeSubtopic);
        const choose = async (choice:string) => {
          setBusyAction("review");
          try {
            await apiFetch(`/api/courses/${course.id}/review/${id}?choice=${choice}`, {method:"POST"});
            await loadCourse();
          } catch(e){setError(e instanceof Error ? e.message : "Could not place exercise");}
          finally {setBusyAction(null);}
        };
        return <section key={id} className="study-card p-5 space-y-3 text-sm">
          <p className="text-xs font-semibold">Place exercises · {reviews.length} pending</p>
          <h2>{q.Title} · {q.Tier}</h2>
          {q.Crop ? <img className="max-h-52 bg-white" src={`/api/uploads/${q.Crop}`} alt={q.Title}/> : <p>{q.Text}</p>}
          <div className="flex flex-wrap gap-2">
            {sub(q.Existing) && <button className="study-tag p-3" disabled={!!busyAction} onClick={()=>choose("existing")}>Use {sub(q.Existing)}</button>}
            <button className="study-tag p-3" disabled={!!busyAction} onClick={()=>choose("new")}>
              Create {q.NewTopic || topic(q.Parent)} / {q.NewSubtopic} · {before ? `before ${before}` : "at the end"}
            </button>
          </div>
        </section>;
      })}

      <TopicAccordion courseId={course.id} topics={course.topics} onRefresh={loadCourse} onUpload={upload} />

      <CourseUploadModal
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        existingCourseId={course.id}
        documents={course.documents}
        topicId={uploadTopicId}
        onCompleted={() => loadCourse()}
      />
    </div>
  );
}
