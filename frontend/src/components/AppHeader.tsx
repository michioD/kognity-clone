"use client";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Flame,
  GraduationCap,
  BarChart3,
  CalendarClock,
  Moon,
  Sun,
  FolderSync,
  FileCode2,
  SlidersHorizontal,
  X,
  Save,
  Loader2,
} from "lucide-react";
import { useAppContext } from "@/lib/AppContext";
import { apiFetch, SkillOut } from "@/lib/api";
import { CostBadge } from "./CostBadge";

const NAV_ITEMS = [
  { href: "/", label: "Courses", icon: Flame },
  { href: "/analytics", label: "Spend & Config", icon: BarChart3 },
];

export function AppHeader() {
  const pathname = usePathname();
  const { simulateDays, setSimulateDays, theme, toggleTheme, triggerSyncNotice } = useAppContext();

  const [controlsOpen, setControlsOpen] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [skillsOpen, setSkillsOpen] = useState(false);
  const [skills, setSkills] = useState<SkillOut[]>([]);
  const [activeSkill, setActiveSkill] = useState<SkillOut | null>(null);
  const [skillText, setSkillText] = useState("");
  const [savingSkill, setSavingSkill] = useState(false);
  const dropdownRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (dropdownRef.current && !dropdownRef.current.contains(e.target as Node)) {
        setControlsOpen(false);
      }
    };
    if (controlsOpen) document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, [controlsOpen]);

  const handleResync = async () => {
    setSyncing(true);
    try {
      const res = await apiFetch<{ courses_synced: number; files_added: number; crops_created: number }>(
        "/api/sync/resync",
        { method: "POST" }
      );
      triggerSyncNotice(`Synced ${res.courses_synced} courses (+${res.files_added} files, +${res.crops_created} crops)`);
      setControlsOpen(false);
    } finally {
      setSyncing(false);
    }
  };

  const openSkillsDrawer = async () => {
    setControlsOpen(false);
    setSkillsOpen(true);
    const list = await apiFetch<SkillOut[]>("/api/skills");
    setSkills(list);
    if (list.length > 0 && !activeSkill) {
      setActiveSkill(list[0]);
      setSkillText(list[0].content);
    }
  };

  const saveSkill = async () => {
    if (!activeSkill) return;
    setSavingSkill(true);
    try {
      const updated = await apiFetch<SkillOut>(`/api/skills/${activeSkill.filename}`, {
        method: "PUT",
        body: JSON.stringify({ content: skillText }),
      });
      setSkills((prev) => prev.map((s) => (s.filename === updated.filename ? updated : s)));
      setActiveSkill(updated);
    } finally {
      setSavingSkill(false);
    }
  };

  return (
    <>
      <header className="sticky top-0 z-40 border-b border-slate-200 bg-white/95 backdrop-blur dark:border-slate-800 dark:bg-slate-950/95">
        <div className="mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-2.5">
          <div className="flex items-center gap-5">
            <Link href="/" className="flex items-center gap-2 font-bold text-slate-900 dark:text-slate-100 tracking-tight">
              <span className="flex h-7 w-7 items-center justify-center rounded-md bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900">
                <GraduationCap className="h-4 w-4" />
              </span>
              <span className="text-sm font-bold">Cognity</span>
            </Link>

            <nav className="flex items-center gap-1">
              {NAV_ITEMS.map(({ href, label, icon: Icon }) => {
                const active = href === "/" ? pathname === "/" || pathname.startsWith("/courses") : pathname.startsWith(href);
                return (
                  <Link
                    key={href}
                    href={href}
                    className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium transition ${
                      active
                        ? "bg-slate-100 text-slate-900 font-semibold dark:bg-slate-800 dark:text-slate-100"
                        : "text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100"
                    }`}
                  >
                    <Icon className="h-3.5 w-3.5" />
                    {label}
                  </Link>
                );
              })}
            </nav>
          </div>

          <div className="flex items-center gap-2">
            <CostBadge />

            <div className="relative" ref={dropdownRef}>
              <button
                type="button"
                onClick={() => setControlsOpen((o) => !o)}
                className="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
              >
                <SlidersHorizontal className="h-3.5 w-3.5" />
                Controls
                {simulateDays > 0 && (
                  <span className="font-mono text-[10px] text-amber-600 dark:text-amber-400">+{simulateDays}d</span>
                )}
              </button>

              {controlsOpen && (
                <div className="absolute right-0 mt-2 w-64 rounded-lg border border-slate-200 bg-white p-3 shadow-lg space-y-3 dark:border-slate-800 dark:bg-slate-900 z-50">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs text-slate-700 dark:text-slate-200">
                      <span className="inline-flex items-center gap-1.5 font-medium">
                        <CalendarClock className="h-3.5 w-3.5 text-slate-500" />
                        Simulate +Days
                      </span>
                      <span className="font-mono font-semibold">+{simulateDays}d</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={30}
                      step={1}
                      value={simulateDays}
                      onChange={(e) => setSimulateDays(Number(e.target.value))}
                      className="w-full accent-slate-800 dark:accent-slate-200 cursor-pointer"
                      aria-label="Simulate FSRS decay days"
                    />
                  </div>

                  <div className="border-t border-slate-100 dark:border-slate-800 pt-2 space-y-1.5">
                    <button
                      type="button"
                      onClick={handleResync}
                      disabled={syncing}
                      className="w-full flex items-center gap-2 rounded-md px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:text-slate-200 dark:hover:bg-slate-800"
                    >
                      {syncing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FolderSync className="h-3.5 w-3.5" />}
                      Resync course-dir/
                    </button>

                    <button
                      type="button"
                      onClick={openSkillsDrawer}
                      className="w-full flex items-center gap-2 rounded-md px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                    >
                      <FileCode2 className="h-3.5 w-3.5" />
                      Skills (SKILL.md)
                    </button>
                  </div>
                </div>
              )}
            </div>

            <button
              type="button"
              onClick={toggleTheme}
              className="inline-flex h-8 w-8 items-center justify-center rounded-md border border-slate-200 bg-white text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800 transition"
              title={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
              aria-label="Toggle dark mode"
            >
              {theme === "dark" ? <Sun className="h-4 w-4 text-amber-400" /> : <Moon className="h-4 w-4" />}
            </button>
          </div>
        </div>
      </header>

      {/* Skills Drawer */}
      {skillsOpen && (
        <div className="fixed inset-0 z-50 flex justify-end bg-slate-950/60 backdrop-blur-[1px]">
          <div className="flex h-full w-full max-w-xl flex-col bg-white p-5 shadow-2xl dark:bg-slate-900 dark:border-l dark:border-slate-800 space-y-4">
            <div className="flex items-center justify-between border-b border-slate-200 pb-3 dark:border-slate-800">
              <div className="flex items-center gap-2">
                <FileCode2 className="h-4 w-4 text-slate-600 dark:text-slate-300" />
                <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">SKILL.md Prompt Manager</h2>
              </div>
              <button
                type="button"
                onClick={() => setSkillsOpen(false)}
                className="rounded-lg p-1 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="flex flex-wrap gap-1.5">
              {skills.map((s) => (
                <button
                  key={s.filename}
                  type="button"
                  onClick={() => {
                    setActiveSkill(s);
                    setSkillText(s.content);
                  }}
                  className={`rounded-md px-2.5 py-1 font-mono text-xs ${
                    activeSkill?.filename === s.filename
                      ? "bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 font-semibold"
                      : "border border-slate-200 bg-slate-50 text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
                  }`}
                >
                  {s.filename}
                </button>
              ))}
            </div>

            <textarea
              value={skillText}
              onChange={(e) => setSkillText(e.target.value)}
              className="flex-1 w-full rounded-lg border border-slate-300 p-3 font-mono text-xs text-slate-800 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
            />

            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={saveSkill}
                disabled={savingSkill || !activeSkill}
                className="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-40 dark:bg-slate-100 dark:text-slate-900"
              >
                <Save className="h-3.5 w-3.5" /> Save {activeSkill?.filename}
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
