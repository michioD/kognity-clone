"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { AlertCircle, CheckCircle2, Loader2, Pencil, Plus, Sparkles, Trash2 } from "lucide-react";
import { apiFetch, CourseSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";
import { CourseUploadModal } from "@/components/CourseUploadModal";

interface ContextMenuState {
  x: number;
  y: number;
  course: CourseSummary;
}

export default function CourseDashboardPage() {
  const { simulateDays, syncVersion, syncNotice } = useAppContext();
  const [courses, setCourses] = useState<CourseSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [uploadModalOpen, setUploadModalOpen] = useState(false);

  // Right-click context menu & modals
  const [contextMenu, setContextMenu] = useState<ContextMenuState | null>(null);
  const [renameTarget, setRenameTarget] = useState<CourseSummary | null>(null);
  const [renameCode, setRenameCode] = useState("");
  const [renameTitle, setRenameTitle] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<CourseSummary | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const loadDashboard = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const courseList = await apiFetch<CourseSummary[]>(
        `/api/courses?simulate_days=${simulateDays}`
      );
      setCourses(courseList);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Failed to load courses");
    } finally {
      setLoading(false);
    }
  }, [simulateDays]);

  useEffect(() => {
    loadDashboard();
  }, [loadDashboard, syncVersion]);

  // Dismiss context menu on click, scroll, or Escape
  useEffect(() => {
    const closeMenu = () => setContextMenu(null);
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setContextMenu(null);
        if (!actionBusy) {
          setRenameTarget(null);
          setDeleteTarget(null);
        }
      }
    };
    window.addEventListener("click", closeMenu);
    window.addEventListener("scroll", closeMenu, true);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("click", closeMenu);
      window.removeEventListener("scroll", closeMenu, true);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [actionBusy]);

  const handleRowContextMenu = (e: React.MouseEvent, course: CourseSummary) => {
    e.preventDefault();
    const maxX = typeof window !== "undefined" ? window.innerWidth - 170 : e.clientX;
    const maxY = typeof window !== "undefined" ? window.innerHeight - 100 : e.clientY;
    setContextMenu({
      x: Math.max(8, Math.min(e.clientX, maxX)),
      y: Math.max(8, Math.min(e.clientY, maxY)),
      course,
    });
  };

  const openRenameModal = (course: CourseSummary) => {
    setContextMenu(null);
    setRenameTarget(course);
    setRenameCode(course.code);
    setRenameTitle(course.title);
  };

  const openDeleteModal = (course: CourseSummary) => {
    setContextMenu(null);
    setDeleteTarget(course);
  };

  const handleRenameSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!renameTarget || !renameTitle.trim()) return;
    setActionBusy(true);
    setError(null);
    try {
      const updated = await apiFetch<CourseSummary>(`/api/courses/${renameTarget.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          code: renameCode.trim() || renameTarget.code,
          title: renameTitle.trim(),
        }),
      });
      setCourses((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      setRenameTarget(null);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to rename course");
    } finally {
      setActionBusy(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setActionBusy(true);
    setError(null);
    try {
      await apiFetch(`/api/courses/${deleteTarget.id}`, { method: "DELETE" });
      setCourses((prev) => prev.filter((c) => c.id !== deleteTarget.id));
      setDeleteTarget(null);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to delete course");
    } finally {
      setActionBusy(false);
    }
  };

  return (
    <div className="max-w-2xl mx-auto py-4 space-y-3">
      {syncNotice && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-slate-100 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-300">
          <CheckCircle2 className="w-3.5 h-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
          <span>{syncNotice}</span>
        </div>
      )}

      {simulateDays > 0 && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-xs text-amber-800 dark:text-amber-200">
          <Sparkles className="w-3.5 h-3.5 shrink-0" />
          <span>
            Simulating +{simulateDays} day{simulateDays === 1 ? "" : "s"} of decay.
          </span>
        </div>
      )}

      {error && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs text-rose-700 dark:text-rose-300">
          <AlertCircle className="w-3.5 h-3.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {loading && courses.length === 0 ? (
        <div className="space-y-3">
          {[1, 2, 3, 4].map((i) => (
            <div
              key={i}
              className="h-14 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 animate-pulse"
            />
          ))}
        </div>
      ) : (
        <div className="space-y-3">
          {courses.map((course) => (
            <Link
              key={course.id}
              href={`/courses/${course.id}`}
              onContextMenu={(e) => handleRowContextMenu(e, course)}
              title="Right-click to rename or delete"
              className="flex items-center justify-between gap-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-slate-400 dark:hover:border-slate-600 px-4 py-3.5 transition-colors"
            >
              <div className="flex-1 min-w-0">
                <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate block">
                  {course.code} — {course.title}
                </span>
              </div>

              <div className="w-44 sm:w-56 shrink-0">
                <StrengthBar
                  masteryPct={course.mastery_pct}
                  label="Mastery"
                  compact
                />
              </div>
            </Link>
          ))}

          <button
            type="button"
            onClick={() => setUploadModalOpen(true)}
            className="w-full rounded-lg border border-dashed border-slate-300 dark:border-slate-700 hover:border-slate-500 dark:hover:border-slate-500 bg-slate-50/50 dark:bg-slate-900/40 px-4 py-3 flex items-center justify-center gap-2 text-sm font-medium text-slate-700 dark:text-slate-300 transition-colors"
          >
            <Plus className="w-4 h-4" />
            Add a course (+)
          </button>
        </div>
      )}

      {/* Right-Click Context Menu */}
      {contextMenu && (
        <div
          style={{ left: contextMenu.x, top: contextMenu.y }}
          onClick={(e) => e.stopPropagation()}
          className="fixed z-50 w-40 rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 shadow-lg py-1 text-xs"
        >
          <button
            type="button"
            onClick={() => openRenameModal(contextMenu.course)}
            className="w-full flex items-center gap-2 px-3 py-2 text-left text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <Pencil className="w-3.5 h-3.5" />
            Rename
          </button>
          <button
            type="button"
            onClick={() => openDeleteModal(contextMenu.course)}
            className="w-full flex items-center gap-2 px-3 py-2 text-left text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/50"
          >
            <Trash2 className="w-3.5 h-3.5" />
            Delete
          </button>
        </div>
      )}

      {/* Rename Course Modal */}
      {renameTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-[1px]">
          <form
            onSubmit={handleRenameSubmit}
            className="w-full max-w-md rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 shadow-xl space-y-4"
          >
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              Rename Course
            </h2>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
              <div>
                <label className="block font-medium text-slate-700 dark:text-slate-300 mb-1">
                  Code
                </label>
                <input
                  value={renameCode}
                  onChange={(e) => setRenameCode(e.target.value)}
                  className="w-full rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1.5 font-mono text-slate-900 dark:text-slate-100"
                />
              </div>
              <div className="sm:col-span-2">
                <label className="block font-medium text-slate-700 dark:text-slate-300 mb-1">
                  Course Name
                </label>
                <input
                  required
                  autoFocus
                  value={renameTitle}
                  onChange={(e) => setRenameTitle(e.target.value)}
                  className="w-full rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 px-2.5 py-1.5 text-slate-900 dark:text-slate-100"
                />
              </div>
            </div>

            <div className="flex justify-end gap-2">
              <button
                type="button"
                disabled={actionBusy}
                onClick={() => setRenameTarget(null)}
                className="px-3 py-1.5 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={actionBusy || !renameTitle.trim()}
                className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-md text-xs font-semibold bg-slate-900 text-white hover:bg-slate-800 disabled:opacity-50 dark:bg-slate-100 dark:text-slate-900"
              >
                {actionBusy && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                Save
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Delete Confirmation Modal */}
      {deleteTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-[1px]">
          <div className="w-full max-w-md rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 shadow-xl space-y-4">
            <div className="space-y-1.5">
              <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
                Delete course?
              </h2>
              <p className="text-xs text-slate-600 dark:text-slate-400">
                Are you sure you want to delete{" "}
                <strong className="text-slate-900 dark:text-slate-100">
                  {deleteTarget.code} — {deleteTarget.title}
                </strong>
                ? This removes all its topics, problems, attempts, and ingested documents from the database.
              </p>
            </div>

            <div className="flex justify-end gap-2">
              <button
                type="button"
                disabled={actionBusy}
                onClick={() => setDeleteTarget(null)}
                className="px-3 py-1.5 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={actionBusy}
                onClick={handleConfirmDelete}
                className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-md text-xs font-semibold bg-rose-600 text-white hover:bg-rose-700 disabled:opacity-50"
              >
                {actionBusy && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                Delete
              </button>
            </div>
          </div>
        </div>
      )}

      <CourseUploadModal
        open={uploadModalOpen}
        onClose={() => setUploadModalOpen(false)}
        onCompleted={() => loadDashboard()}
      />
    </div>
  );
}
