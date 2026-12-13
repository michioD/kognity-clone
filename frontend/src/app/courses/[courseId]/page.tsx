"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  ArrowLeft,
  Clock,
  Cpu,
  FileText,
  Loader2,
  PlusCircle,
  Scissors,
  Sparkles,
  Upload,
  Zap,
  AlertCircle,
  CheckCircle2,
  BookOpen,
} from "lucide-react";
import { apiFetch, CourseAccordionDetail, SubtopicSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";
import { TopicAccordion } from "@/components/TopicAccordion";
import { PdfSnipper } from "@/components/PdfSnipper";
import { CourseUploadModal } from "@/components/CourseUploadModal";

export default function CourseAccordionPage() {
  const params = useParams<{ courseId: string }>();
  const courseId = Number(params.courseId);
  const { simulateDays, syncVersion, refreshUsage } = useAppContext();

  const [course, setCourse] = useState<CourseAccordionDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);

  const [showSnipper, setShowSnipper] = useState(false);
  const [selectedDocId, setSelectedDocId] = useState<number | null>(null);
  const [showManualForm, setShowManualForm] = useState(false);
  const [uploadOpen, setUploadOpen] = useState(false);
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
      setCourse(data);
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
          ? `Generated ${created.length} parameterized drill(s) at $0.00 API cost.`
          : "No new drills added (course may not have deterministic drill generators yet)."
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
        Loading course topics...
      </div>
    );
  }

  if (!course) {
    return (
      <div className="space-y-4">
        <Link
          href="/"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
        >
          <ArrowLeft className="w-4 h-4" />
          Back to Courses
        </Link>
        <div className="p-4 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
          {error || "Course not found."}
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Breadcrumb */}
      <div className="flex items-center justify-between gap-4">
        <Link
          href="/"
          className="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100"
        >
          <ArrowLeft className="w-4 h-4" />
          All Courses
        </Link>
        {course.notation_sheet && (
          <button
            type="button"
            onClick={() => setShowNotation((v) => !v)}
            className="inline-flex items-center gap-1.5 text-xs font-medium px-2.5 py-1 rounded-md border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <BookOpen className="w-3.5 h-3.5" />
            {showNotation ? "Hide Notation Sheet" : "Course Notation Sheet"}
          </button>
        )}
      </div>

      {/* Course Top Bar */}
      <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 space-y-4 shadow-xs">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 text-xs font-mono font-semibold">
                {course.code}
              </span>
              <h1 className="text-2xl font-bold text-slate-900 dark:text-slate-100">
                {course.title}
              </h1>
            </div>
            {course.description && (
              <p className="text-sm text-slate-600 dark:text-slate-400">
                {course.description}
              </p>
            )}
            <div className="flex flex-wrap items-center gap-4 text-xs text-slate-500 dark:text-slate-400 pt-1">
              <span className="inline-flex items-center gap-1">
                <Clock className="w-3.5 h-3.5" />
                {course.hours_spent.toFixed(1)} hrs spent
              </span>
              <span className="inline-flex items-center gap-1">
                <FileText className="w-3.5 h-3.5" />
                {course.documents.length} source file(s)
              </span>
              <span className="font-medium text-slate-700 dark:text-slate-300">
                Easy {course.easy_conquered}/{course.easy_total} · Medium{" "}
                {course.medium_conquered}/{course.medium_total} · Hard{" "}
                {course.hard_conquered}/{course.hard_total}
              </span>
            </div>
          </div>

          <div className="lg:w-80 shrink-0">
            <StrengthBar
              masteryPct={course.mastery_pct}
              label="Course Mastery"
            />
          </div>
        </div>

        {/* Action Toolbar */}
        <div className="flex flex-wrap items-center gap-2 pt-3 border-t border-slate-100 dark:border-slate-800">
          <button
            type="button"
            onClick={handleCalibrateBatch}
            disabled={busyAction !== null}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold bg-indigo-600 hover:bg-indigo-700 disabled:opacity-60 text-white transition-colors"
          >
            {busyAction === "calibrate" ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <Sparkles className="w-3.5 h-3.5" />
            )}
            Calibrate Unscored Bank (Flex/Batch)
          </button>

          <button
            type="button"
            onClick={handleConvertOcr}
            disabled={busyAction !== null}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-700 disabled:opacity-60"
          >
            {busyAction === "ocr" ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <Cpu className="w-3.5 h-3.5" />
            )}
            Convert Bank Locally ($0)
          </button>

          <button
            type="button"
            onClick={handleGenerateDrills}
            disabled={busyAction !== null}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-100 dark:hover:bg-emerald-900/50 disabled:opacity-60"
          >
            {busyAction === "drills" ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <Zap className="w-3.5 h-3.5" />
            )}
            +3 Drills ($0)
          </button>

          <button
            type="button"
            onClick={() => setUploadOpen(true)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-700"
          >
            <Upload className="w-3.5 h-3.5" />
            Upload Materials
          </button>

          <button
            type="button"
            onClick={() => setShowManualForm((v) => !v)}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors ${
              showManualForm
                ? "border-indigo-400 bg-indigo-50 dark:bg-indigo-950/60 text-indigo-700 dark:text-indigo-300"
                : "border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-700"
            }`}
          >
            <PlusCircle className="w-3.5 h-3.5" />
            Paste Textbook Exercise
          </button>

          <button
            type="button"
            onClick={() => setShowSnipper((v) => !v)}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors ${
              showSnipper
                ? "border-amber-400 bg-amber-50 dark:bg-amber-950/60 text-amber-800 dark:text-amber-300"
                : "border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-700"
            }`}
          >
            <Scissors className="w-3.5 h-3.5" />
            PDF Snipper ({pdfDocs.length})
          </button>
        </div>
      </div>

      {/* Feedback Banners */}
      {actionMsg && (
        <div className="flex items-center gap-2 px-4 py-2.5 rounded-lg bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 text-sm text-emerald-800 dark:text-emerald-200">
          <CheckCircle2 className="w-4 h-4 shrink-0" />
          <span>{actionMsg}</span>
        </div>
      )}

      {error && (
        <div className="flex items-center gap-2 px-4 py-2.5 rounded-lg bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
          <AlertCircle className="w-4 h-4 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {/* Notation Sheet */}
      {showNotation && course.notation_sheet && (
        <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900/70 p-4">
          <h2 className="text-xs font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-2">
            Course Notation &amp; Formula Prefix (Cached Across Agent Calls)
          </h2>
          <pre className="text-xs font-mono whitespace-pre-wrap text-slate-700 dark:text-slate-300">
            {course.notation_sheet}
          </pre>
        </div>
      )}

      {/* Manual Textbook Exercise Intake */}
      {showManualForm && (
        <form
          onSubmit={handleManualSubmit}
          className="rounded-xl border border-indigo-200 dark:border-indigo-800 bg-white dark:bg-slate-900 p-5 space-y-4"
        >
          <div className="flex items-center justify-between">
            <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">
              Paste Textbook Exercise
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
                placeholder="e.g., Sutton & Barto Ex 3.12 — Bellman Optimality"
                className="w-full px-3 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              />
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Subtopic
              </label>
              <select
                value={manualSubtopicId}
                onChange={(e) => setManualSubtopicId(Number(e.target.value))}
                className="w-full px-3 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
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
                  Conceptual Tier
                </label>
                <select
                  value={manualTier}
                  onChange={(e) =>
                    setManualTier(e.target.value as "easy" | "medium" | "hard")
                  }
                  className="w-full px-2.5 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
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
                  className="w-full px-2.5 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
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
                className="w-full px-3 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                Canonical Answer (optional deterministic match)
              </label>
              <input
                type="text"
                value={manualCanonical}
                onChange={(e) => setManualCanonical(e.target.value)}
                placeholder="e.g., 0.75 or R + gamma * max_a Q(s', a)"
                className="w-full px-3 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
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
              className="w-full px-3 py-2 text-sm font-mono rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
            />
          </div>

          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setShowManualForm(false)}
              className="px-3 py-1.5 text-sm rounded-lg border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busyAction === "manual"}
              className="inline-flex items-center gap-1.5 px-4 py-1.5 text-sm font-semibold rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white disabled:opacity-60"
            >
              {busyAction === "manual" && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Save Exercise
            </button>
          </div>
        </form>
      )}

      {/* PDF Drag-to-Crop Snipper */}
      {showSnipper && (
        <div className="rounded-xl border border-amber-200 dark:border-amber-800 bg-white dark:bg-slate-900 p-5 space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">
                PDF Drag-to-Crop Exercise Snipper
              </h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Drag over any multi-column exam problem or diagram to crop it directly into a subtopic.
              </p>
            </div>
            {pdfDocs.length > 0 && (
              <select
                value={selectedPdf?.id ?? ""}
                onChange={(e) => setSelectedDocId(Number(e.target.value))}
                className="px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100"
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
            <div className="text-sm text-slate-500 dark:text-slate-400 py-4">
              No PDF files ingested for this course yet. Upload PDFs via &ldquo;Upload Materials&rdquo; or drop them into your course-dir folder.
            </div>
          )}
        </div>
      )}

      {/* Main Collapsible Topic -> Subtopic -> Problem Accordion */}
      <TopicAccordion courseId={course.id} topics={course.topics} />

      <CourseUploadModal
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        existingCourseId={course.id}
        onCompleted={() => loadCourse()}
      />
    </div>
  );
}
