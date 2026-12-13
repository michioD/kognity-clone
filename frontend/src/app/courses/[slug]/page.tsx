"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  CheckCircle2,
  Cpu,
  Crop,
  FileText,
  Gauge,
  Loader2,
  Play,
  PlusCircle,
  Sparkles,
} from "lucide-react";
import { apiFetch, CourseDetail, CourseFileOut, ExerciseOut, TopicSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { PrereqGraph } from "@/components/PrereqGraph";
import { StrengthBar } from "@/components/StrengthBar";
import { PdfSnipper } from "@/components/PdfSnipper";
import { MathRenderer } from "@/components/MathRenderer";

export default function CoursePage() {
  const params = useParams<{ slug: string }>();
  const slug = params.slug;
  const { simulateDays, refreshUsage } = useAppContext();

  const [course, setCourse] = useState<CourseDetail | null>(null);
  const [exercises, setExercises] = useState<ExerciseOut[]>([]);
  const [selectedTopic, setSelectedTopic] = useState<TopicSummary | null>(null);
  const [tierFilter, setTierFilter] = useState<string>("all");
  const [activeTab, setActiveTab] = useState<"practice" | "snipper" | "manual">("practice");
  const [selectedPdf, setSelectedPdf] = useState<CourseFileOut | null>(null);

  const [busyMsg, setBusyMsg] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Manual textbook exercise intake form
  const [manualTitle, setManualTitle] = useState("");
  const [manualProblem, setManualProblem] = useState("");
  const [manualNotation, setManualNotation] = useState("");
  const [manualAnswer, setManualAnswer] = useState("");
  const [manualTier, setManualTier] = useState<"" | "5m" | "10m" | "20+m">("");

  const loadCourse = useCallback(async () => {
    const detail = await apiFetch<CourseDetail>(`/api/courses/${slug}?simulate_days=${simulateDays}`);
    setCourse(detail);
    const exList = await apiFetch<ExerciseOut[]>(`/api/exercises?course_id=${detail.id}`);
    setExercises(exList);
    const pdfs = detail.files.filter((f) => f.file_type === "pdf");
    if (pdfs.length > 0 && !selectedPdf) {
      setSelectedPdf(pdfs[0]);
    }
  }, [slug, simulateDays, selectedPdf]);

  useEffect(() => {
    loadCourse();
  }, [loadCourse]);

  const handleGenerateDrills = async (tier: "5m" | "10m") => {
    if (!course) return;
    setBusyMsg(`Generating $0 ${tier} deterministic drills...`);
    setNotice(null);
    try {
      const created = await apiFetch<ExerciseOut[]>("/api/exercises/drills/generate", {
        method: "POST",
        body: JSON.stringify({
          course_slug: course.slug,
          topic_slug: selectedTopic?.slug || null,
          difficulty_tier: tier,
          count: 3,
        }),
      });
      setNotice(`Generated ${created.length} deterministic ${tier} drills at $0.00 API cost.`);
      await loadCourse();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to generate drills");
    } finally {
      setBusyMsg(null);
    }
  };

  const handleConvertBankOcr = async () => {
    if (!course) return;
    setBusyMsg("Running local GLM-OCR on pending crops ($0 API cost)...");
    setNotice(null);
    try {
      const res = await apiFetch<{ processed: number; ocr_done: number; fallback_text: number }>(
        `/api/exercises/ocr/convert-bank?course_id=${course.id}&limit=25`,
        { method: "POST" }
      );
      setNotice(`Local OCR processed ${res.processed} crops (${res.ocr_done} GLM-OCR, ${res.fallback_text} fallback text).`);
      await loadCourse();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Local OCR failed");
    } finally {
      setBusyMsg(null);
    }
  };

  const handleCalibrateBatch = async () => {
    if (!course) return;
    setBusyMsg("Calibrating unscored bank in 25-question Flex/Batch chunks...");
    setNotice(null);
    try {
      const res = await apiFetch<{ calibrated_count: number; chunks_processed: number; total_cost_usd: number; errors: string[] }>(
        `/api/exercises/calibrate-batch?course_id=${course.id}`,
        { method: "POST" }
      );
      setNotice(
        `Calibrated ${res.calibrated_count} exercises across ${res.chunks_processed} chunk(s) ($${res.total_cost_usd.toFixed(5)}).` +
          (res.errors.length ? ` Note: ${res.errors[0]}` : "")
      );
      await loadCourse();
      await refreshUsage();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Batch calibration failed");
    } finally {
      setBusyMsg(null);
    }
  };

  const handleCreateManual = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!course || !manualTitle.trim() || !manualProblem.trim()) return;
    setBusyMsg("Saving textbook exercise...");
    try {
      const created = await apiFetch<ExerciseOut>("/api/exercises/manual", {
        method: "POST",
        body: JSON.stringify({
          course_id: course.id,
          topic_id: selectedTopic?.id || course.topics[0]?.id || null,
          title: manualTitle,
          problem_markdown: manualProblem,
          chapter_notation: manualNotation,
          difficulty_tier: manualTier || null,
          canonical_answer: manualAnswer || null,
        }),
      });
      setManualTitle("");
      setManualProblem("");
      setManualNotation("");
      setManualAnswer("");
      setManualTier("");
      setNotice(`Added "${created.title}" (${created.difficulty_tier}).`);
      setActiveTab("practice");
      await loadCourse();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to add exercise");
    } finally {
      setBusyMsg(null);
    }
  };

  if (!course) {
    return (
      <div className="flex items-center justify-center py-20 text-sm text-slate-500">
        <Loader2 className="h-5 w-5 animate-spin mr-2" /> Loading course...
      </div>
    );
  }

  const pdfFiles = course.files.filter((f) => f.file_type === "pdf");
  const filteredExercises = exercises.filter((ex) => {
    if (selectedTopic && ex.topic_id !== selectedTopic.id) return false;
    if (tierFilter !== "all" && ex.difficulty_tier !== tierFilter) return false;
    return true;
  });

  return (
    <div className="space-y-6">
      {/* Course Header */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs space-y-4 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex flex-col lg:flex-row lg:items-start justify-between gap-4">
          <div>
            <div className="flex items-center gap-2">
              <span className="rounded-md bg-blue-600 px-2 py-0.5 font-mono text-xs font-bold text-white">
                {course.code}
              </span>
              <span className="text-xs font-mono text-slate-500 dark:text-slate-400">
                {course.file_count} indexed files · {course.exercise_count} exercises
              </span>
            </div>
            <h1 className="mt-1.5 text-2xl font-extrabold tracking-tight text-slate-900 dark:text-slate-100">{course.title}</h1>
            <p className="mt-1 text-sm text-slate-600 dark:text-slate-400 max-w-3xl">{course.description}</p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => handleGenerateDrills("5m")}
              disabled={Boolean(busyMsg)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-2 text-xs font-semibold text-white hover:bg-emerald-700 disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5" /> +3 Drills 5m ($0)
            </button>
            <button
              type="button"
              onClick={() => handleGenerateDrills("10m")}
              disabled={Boolean(busyMsg)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-2 text-xs font-semibold text-white hover:bg-indigo-700 disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5" /> +3 Drills 10m ($0)
            </button>
            <button
              type="button"
              onClick={handleConvertBankOcr}
              disabled={Boolean(busyMsg)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            >
              <Cpu className="h-3.5 w-3.5" /> Convert Bank Locally
            </button>
            <button
              type="button"
              onClick={handleCalibrateBatch}
              disabled={Boolean(busyMsg)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-xs font-semibold text-amber-900 hover:bg-amber-100 disabled:opacity-50 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200 dark:hover:bg-amber-900/60"
            >
              <Gauge className="h-3.5 w-3.5" /> Calibrate Unscored Bank (Flex/Batch)
            </button>
          </div>
        </div>

        {(busyMsg || notice) && (
          <div className="flex items-center gap-2 rounded-lg border border-blue-200 bg-blue-50 px-3.5 py-2 text-xs font-medium text-blue-900 dark:border-blue-900 dark:bg-blue-950/50 dark:text-blue-200">
            {busyMsg ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <CheckCircle2 className="h-3.5 w-3.5" />}
            {busyMsg || notice}
          </div>
        )}

        {/* Prerequisite DAG */}
        <PrereqGraph
          topics={course.topics}
          selectedTopicId={selectedTopic?.id ?? null}
          onSelectTopic={(t) => setSelectedTopic((prev) => (prev?.id === t.id ? null : t))}
        />
      </section>

      {/* Sub-navigation Tabs */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex rounded-xl border border-slate-200 bg-white p-1 dark:border-slate-800 dark:bg-slate-900">
          <button
            type="button"
            onClick={() => setActiveTab("practice")}
            className={`rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
              activeTab === "practice" ? "bg-blue-600 text-white" : "text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
            }`}
          >
            Exercise Bank ({filteredExercises.length})
          </button>
          <button
            type="button"
            onClick={() => setActiveTab("snipper")}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
              activeTab === "snipper" ? "bg-blue-600 text-white" : "text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
            }`}
          >
            <Crop className="h-3.5 w-3.5" /> PDF Viewer &amp; Drag-to-Crop Snipper ({pdfFiles.length})
          </button>
          <button
            type="button"
            onClick={() => setActiveTab("manual")}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
              activeTab === "manual" ? "bg-blue-600 text-white" : "text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
            }`}
          >
            <PlusCircle className="h-3.5 w-3.5" /> Paste Textbook Exercise
          </button>
        </div>

        {activeTab === "practice" && (
          <div className="flex items-center gap-2 text-xs">
            {selectedTopic && (
              <button
                type="button"
                onClick={() => setSelectedTopic(null)}
                className="rounded-full bg-blue-50 border border-blue-200 px-2.5 py-1 font-medium text-blue-700 dark:bg-blue-950/60 dark:border-blue-800 dark:text-blue-300"
              >
                Topic: {selectedTopic.title} ×
              </button>
            )}
            {["all", "5m", "10m", "20+m"].map((tier) => (
              <button
                key={tier}
                type="button"
                onClick={() => setTierFilter(tier)}
                className={`rounded-lg border px-2.5 py-1 font-mono font-semibold ${
                  tierFilter === tier
                    ? "border-slate-900 bg-slate-900 text-white dark:border-blue-500 dark:bg-blue-600"
                    : "border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
                }`}
              >
                {tier === "all" ? "All Tiers" : tier}
              </button>
            ))}
          </div>
        )}
      </div>

      {/* Tab 1: Exercise Bank + Topic Sidebar */}
      {activeTab === "practice" && (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
          <div className="lg:col-span-4 space-y-2.5">
            <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 px-1">
              Course Topics &amp; Decay
            </h3>
            {course.topics.map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => setSelectedTopic((prev) => (prev?.id === t.id ? null : t))}
                className={`w-full text-left rounded-xl border p-3.5 transition ${
                  selectedTopic?.id === t.id
                    ? "border-blue-500 bg-blue-50/50 dark:bg-blue-950/40"
                    : "border-slate-200 bg-white hover:border-slate-300 dark:border-slate-800 dark:bg-slate-900 dark:hover:border-slate-700"
                }`}
              >
                <div className="flex items-center justify-between gap-2 mb-1.5">
                  <span className="text-sm font-bold text-slate-900 dark:text-slate-100">{t.title}</span>
                  <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
                    {t.mastery_counts["5m"]?.conquered + t.mastery_counts["10m"]?.conquered + t.mastery_counts["20+m"]?.conquered}/
                    {t.mastery_counts["5m"]?.total + t.mastery_counts["10m"]?.total + t.mastery_counts["20+m"]?.total}
                  </span>
                </div>
                <StrengthBar
                  retrievability={t.retrievability}
                  stabilityDays={t.fsrs_stability}
                  flaggedWeak={t.flagged_weak}
                />
                {t.formula_notes && (
                  <div className="mt-2 pt-2 border-t border-slate-100 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-300">
                    <MathRenderer content={t.formula_notes} />
                  </div>
                )}
              </button>
            ))}
          </div>

          <div className="lg:col-span-8 space-y-3">
            {filteredExercises.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-300 bg-white p-8 text-center text-sm text-slate-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400">
                No exercises match this filter yet. Generate $0 drills, snip from a PDF, or paste a textbook problem.
              </div>
            ) : (
              filteredExercises.map((ex) => (
                <div
                  key={ex.id}
                  className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 hover:border-blue-300 transition dark:border-slate-800 dark:bg-slate-900 dark:hover:border-blue-500"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5 mb-1">
                      <span
                        className={`rounded px-2 py-0.5 font-mono text-[11px] font-bold ${
                          ex.difficulty_tier === "5m"
                            ? "bg-emerald-50 text-emerald-700 border border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800"
                            : ex.difficulty_tier === "10m"
                            ? "bg-amber-50 text-amber-800 border border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800"
                            : "bg-indigo-50 text-indigo-700 border border-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-300 dark:border-indigo-800"
                        }`}
                      >
                        {ex.difficulty_tier}
                      </span>
                      <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                        {ex.source_type}
                      </span>
                      {ex.has_figure && (
                        <span className="rounded bg-purple-50 border border-purple-200 px-2 py-0.5 text-[11px] font-medium text-purple-700 dark:bg-purple-950/60 dark:border-purple-800 dark:text-purple-300">
                          Has Figure
                        </span>
                      )}
                      {ex.reference_status === "READY" && (
                        <span className="rounded bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[11px] font-mono text-emerald-700 dark:bg-emerald-950/60 dark:border-emerald-800 dark:text-emerald-300">
                          Agent 2 READY{ex.reference_sympy_verified ? " · SymPy ✓" : ""}
                        </span>
                      )}
                      {ex.conquered && (
                        <span className="inline-flex items-center gap-1 rounded bg-emerald-600 px-2 py-0.5 text-[11px] font-semibold text-white">
                          <CheckCircle2 className="h-3 w-3" /> Conquered
                        </span>
                      )}
                    </div>
                    <h4 className="text-sm font-bold text-slate-900 dark:text-slate-100">{ex.title}</h4>
                    <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                      {ex.topic_title || "Unassigned Topic"} · OCR: {ex.ocr_status} · Elo {Math.round(ex.difficulty_elo)}
                    </p>
                  </div>

                  <Link
                    href={`/practice/${ex.id}`}
                    className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-700 shrink-0"
                  >
                    <Play className="h-3.5 w-3.5" /> Solve
                  </Link>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* Tab 2: PDF Viewer & Drag-to-Crop Snipper */}
      {activeTab === "snipper" && (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          <div className="lg:col-span-4 rounded-xl border border-slate-200 bg-white p-3 space-y-2 max-h-[760px] overflow-y-auto dark:border-slate-800 dark:bg-slate-900">
            <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 px-1">
              Course PDFs ({pdfFiles.length})
            </h3>
            {pdfFiles.length === 0 ? (
              <p className="text-xs text-slate-500 dark:text-slate-400 p-2">
                No PDFs ingested in this course folder yet. Add PDFs to <code>course-dir/</code> and click Resync.
              </p>
            ) : (
              pdfFiles.map((f) => (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => setSelectedPdf(f)}
                  className={`w-full text-left flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs transition ${
                    selectedPdf?.id === f.id
                      ? "border-blue-500 bg-blue-50 text-blue-900 font-semibold dark:bg-blue-950/60 dark:text-blue-200"
                      : "border-slate-200 hover:bg-slate-50 text-slate-700 dark:border-slate-800 dark:text-slate-300 dark:hover:bg-slate-800"
                  }`}
                >
                  <span className="inline-flex items-center gap-2 truncate">
                    <FileText className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                    <span className="truncate">{f.relative_path}</span>
                  </span>
                  <span className="font-mono text-[10px] text-slate-400 shrink-0">{f.page_count}p</span>
                </button>
              ))
            )}
          </div>

          <div className="lg:col-span-8">
            {selectedPdf ? (
              <PdfSnipper
                file={selectedPdf}
                topics={course.topics}
                onCropCreated={() => {
                  loadCourse();
                }}
              />
            ) : (
              <div className="rounded-xl border border-dashed border-slate-300 bg-white p-12 text-center text-sm text-slate-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400">
                Select a PDF on the left to browse pages and drag-to-crop exercises.
              </div>
            )}
          </div>
        </div>
      )}

      {/* Tab 3: Manual Textbook Exercise Intake */}
      {activeTab === "manual" && (
        <form onSubmit={handleCreateManual} className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4 max-w-3xl dark:border-slate-800 dark:bg-slate-900">
          <h3 className="text-base font-bold text-slate-900 dark:text-slate-100">Manual Textbook Exercise Intake</h3>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">Title</label>
              <input
                required
                value={manualTitle}
                onChange={(e) => setManualTitle(e.target.value)}
                placeholder="e.g., Sutton & Barto Ex. 3.12"
                className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">Difficulty Tier (blank = auto score)</label>
              <select
                value={manualTier}
                onChange={(e) => setManualTier(e.target.value as "" | "5m" | "10m" | "20+m")}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              >
                <option value="">Auto deterministic cold-start score</option>
                <option value="5m">Easy (5m)</option>
                <option value="10m">Medium (10m)</option>
                <option value="20+m">Hard (20+m)</option>
              </select>
            </div>
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
              Problem Statement (Markdown + KaTeX LaTeX)
            </label>
            <textarea
              required
              rows={5}
              value={manualProblem}
              onChange={(e) => setManualProblem(e.target.value)}
              placeholder="Paste raw exercise text with $...$ or $$...$$ math..."
              className="w-full rounded-lg border border-slate-300 p-3 font-mono text-xs dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
            />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">Chapter Notation (optional)</label>
              <input
                value={manualNotation}
                onChange={(e) => setManualNotation(e.target.value)}
                placeholder="e.g., Discount factor gamma in (0,1), policy pi(a|s)"
                className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">Canonical Answer (optional, enables $0 check)</label>
              <input
                value={manualAnswer}
                onChange={(e) => setManualAnswer(e.target.value)}
                placeholder="e.g., 0.625 or x**2 + 1"
                className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
          </div>

          <button
            type="submit"
            disabled={Boolean(busyMsg)}
            className="rounded-lg bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-700 disabled:opacity-50"
          >
            Save Exercise to Course Bank
          </button>
        </form>
      )}
    </div>
  );
}
