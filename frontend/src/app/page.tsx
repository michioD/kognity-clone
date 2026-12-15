"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { AlertCircle, CheckCircle2, Pencil, Plus, Trash2, Ellipsis, Search, List, Grid2X2, CalendarDays, BookOpen, Clock3, Layers, LibraryBig } from "lucide-react";
import { apiFetch, CourseSummary } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { StrengthBar } from "@/components/StrengthBar";
import { CourseUploadModal } from "@/components/CourseUploadModal";

import { CourseArt, courseTitle, subject, studyTime } from "@/components/CourseArt";
import { Dialog } from "@/components/Dialog";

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
  const [examDate, setExamDate] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<CourseSummary | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const loadDashboard = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const courseList = await apiFetch<CourseSummary[]>(
        `/api/courses?simulate_days=${simulateDays}`
      );
      setCourses(courseList || []);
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
  }, []);

  const handleRowContextMenu = (e: React.MouseEvent, course: CourseSummary) => {
    e.preventDefault();
    const maxX = typeof window !== "undefined" ? window.innerWidth - 172 : e.clientX;
    const maxY = typeof window !== "undefined" ? window.innerHeight - 108 : e.clientY;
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
    setExamDate(course.exam_date ?? "");
  };

  const openDeleteModal = (course: CourseSummary) => {
    setContextMenu(null);
    setDeleteTarget(course);
  };

  const handleRenameSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!renameTarget || !renameTitle.trim()) return;
    setActionBusy(true);
    setActionError(null);
    try {
      const updated = await apiFetch<CourseSummary>(`/api/courses/${renameTarget.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          code: renameCode.trim(),
          title: renameTitle.trim(),
          exam_date: examDate,
        }),
      });
      setCourses((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      setRenameTarget(null);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : "Failed to rename course");
    } finally {
      setActionBusy(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setActionBusy(true);
    setActionError(null);
    try {
      await apiFetch(`/api/courses/${deleteTarget.id}`, { method: "DELETE" });
      setCourses((prev) => prev.filter((c) => c.id !== deleteTarget.id));
      setDeleteTarget(null);
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : "Failed to delete course");
    } finally {
      setActionBusy(false);
    }
  };

  const [query, setQuery] = useState("");
  const [list, setList] = useState(false);
  const [date, setDate] = useState<Date>();
  useEffect(() => {
    setList(localStorage.getItem("cognity-layout") === "list");
    setDate(new Date());
    const timer = setInterval(() => setDate(new Date()), 60000);
    return () => clearInterval(timer);
  }, []);

  const hour = date?.getHours() ?? 12;
  const greeting = hour < 12 ? "morning" : hour < 18 ? "afternoon" : "evening";
  const count = courses.reduce((sum,c) => sum + c.problem_count, 0);
  const hours = courses.reduce((sum,c) => sum + c.hours_spent, 0);
  const visible = courses.filter(c => (c.code + " " + c.title).toLowerCase().includes(query.trim().toLowerCase()));
  const initialLoad = loading && !courses.length;
  const closeDialog = () => {
    setDeleteTarget(null);
    setRenameTarget(null);
    setActionError(null);
  };

  return (
    <>
      <section className="welcome">
        <p><CalendarDays size={16} />{date?.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric" })}</p>
        <h1>Good {greeting}<span>!</span></h1>
        <div className="mt-4 flex flex-wrap gap-2">
          <Link href="/study" className="btn primary">Start Studying</Link>
          <Link href="/study/quick" className="btn">Quick practice</Link>
        </div>
        <div className="summary">
          <span><BookOpen /> <b>{initialLoad ? "–" : courses.length}</b> {courses.length === 1 ? "course" : "courses"}</span>
          <span><Layers /> <b>{initialLoad ? "–" : count}</b> {count === 1 ? "exercise" : "exercises"}</span>
          <span><Clock3 /> <b>{initialLoad ? "–" : studyTime(hours)}</b> studied</span>
        </div>
      </section>

      <div className="library-tools">
        <h2 className="section-title">My courses</h2>
        <label className="search-field">
          <Search size={17} />
          <input type="search" aria-label="Search courses" placeholder="Search courses" value={query} onChange={e => setQuery(e.target.value)} />
        </label>
        <div className="switcher" role="group" aria-label="Course layout">
          {[Grid2X2, List].map((Icon, index) => {
            const name = index ? "List view" : "Grid view";
            return <button key={name} title={name} aria-label={name} aria-pressed={list === !!index}
              onClick={() => {
                setList(!!index);
                localStorage.setItem("cognity-layout", index ? "list" : "grid");
              }}><Icon size={17} /></button>;
          })}
        </div>
        <button className="btn primary" onClick={() => setUploadModalOpen(true)}><Plus size={18} /> Add course</button>
      </div>

      {syncNotice && <p className="notice" role="status"><CheckCircle2 size={16} /> {syncNotice}</p>}
      {simulateDays > 0 && <p className="notice"><Clock3 size={16} /> Simulating {simulateDays} extra {simulateDays === 1 ? "day" : "days"} of decay.</p>}
      {error && <div className="notice error" role="alert">
        <AlertCircle size={17} /> {error}
        <button className="ml-auto font-semibold" onClick={loadDashboard}>Retry</button>
      </div>}
      {initialLoad ? (
        <div className="course-grid" aria-label="Loading courses" role="status">
          {[1,2,3].map(n => <div key={n} className="panel h-64 animate-pulse" />)}
        </div>
      ) : visible.length ? (
        <div className={list ? "course-list" : "course-grid"}>
          {visible.map(course => (
            <article key={course.id} className="panel course-card" data-subject={subject(course)}
              onContextMenu={e => handleRowContextMenu(e, course)}>
              <CourseArt course={course} />
              <div className="course-info">
                {course.code && <span className="code">{course.code}</span>}
                <h3><Link href={`/courses/${course.id}`}>{courseTitle(course)}</Link></h3>
                <div className="metadata">
                  <span><Layers />{course.problem_count} {course.problem_count === 1 ? "exercise" : "exercises"}</span>
                  <span><Clock3 />{studyTime(course.hours_spent)} studied</span>
                </div>
              </div>
              <StrengthBar masteryPct={course.mastery_pct} label="Mastery" />
              <button className="icon-btn more" aria-label={`Manage ${course.code || course.title}`}
                aria-expanded={contextMenu?.course.id === course.id}
                onClick={event => {
                  event.stopPropagation();
                  const rect = event.currentTarget.getBoundingClientRect();
                  setContextMenu(contextMenu?.course.id === course.id ? null : {
                    x: Math.max(8, rect.right - 164), y: Math.min(rect.bottom + 5, window.innerHeight - 108), course
                  });
                }}>
                <Ellipsis size={21} />
              </button>
            </article>
          ))}
        </div>
      ) : !error && (
        <div className="panel empty">
          {courses.length ? <>
            <Search size={30}/><h3>No matching courses</h3>
            <button className="btn" onClick={() => setQuery("")}>Clear search</button>
          </> : <>
            <LibraryBig size={34} /><h3>Build your course library</h3>
            <p>Add your first course, then create topics or upload study materials.</p>
            <button className="btn primary" onClick={() => setUploadModalOpen(true)}><Plus size={16} />Add your first course</button>
          </>}
        </div>
      )}

      {contextMenu && (
        <div style={{ left: contextMenu.x, top: contextMenu.y }} onClick={e => e.stopPropagation()}
          className="popover fixed z-50 w-41" onBlur={e => {
            if (!e.currentTarget.contains(e.relatedTarget)) setContextMenu(null);
          }}>
          <button autoFocus onClick={() => openRenameModal(contextMenu.course)}><Pencil size={15} /> Edit course</button>
          <button onClick={() => openDeleteModal(contextMenu.course)} className="text-rose-600 dark:text-rose-400">
            <Trash2 size={15} />Delete
          </button>
        </div>
      )}

      {renameTarget && (
        <Dialog title="Edit course" busy={actionBusy} onClose={closeDialog}>
          <form onSubmit={handleRenameSubmit} className="space-y-4">
            <label className="field">Course code (optional)<input value={renameCode} onChange={e => setRenameCode(e.target.value)} /></label>
            <label className="field">Course name<input required data-focus value={renameTitle} onChange={e => setRenameTitle(e.target.value)} /></label>
            <label className="field">Next exam <input type="date" value={examDate} onChange={e => setExamDate(e.target.value)} /></label>
            {actionError && <p role="alert" className="notice error">{actionError}</p>}
            <div className="flex justify-end gap-2">
              <button type="button" className="btn" disabled={actionBusy} onClick={closeDialog}>Cancel</button>
              <button className="btn primary" disabled={actionBusy || !renameTitle.trim()}>Save changes</button>
            </div>
          </form>
        </Dialog>
      )}

      {deleteTarget && (
        <Dialog title="Delete course?" busy={actionBusy} onClose={closeDialog}>
          <p>Deleting <strong>{deleteTarget.code ? `${deleteTarget.code} — ` : ""}{deleteTarget.title}</strong> will also remove its topics, exercises, attempts, and documents. This cannot be undone.</p>
          {actionError && <p role="alert" className="notice error">{actionError}</p>}
          <div className="mt-6 flex justify-end gap-2">
            <button className="btn" data-focus disabled={actionBusy} onClick={closeDialog}>Cancel</button>
            <button className="btn danger" disabled={actionBusy} onClick={handleConfirmDelete}>Delete course</button>
          </div>
        </Dialog>
      )}

      <CourseUploadModal open={uploadModalOpen} onClose={() => setUploadModalOpen(false)}
        onCompleted={() => { setQuery(""); loadDashboard(); }} />
    </>
  );
}
