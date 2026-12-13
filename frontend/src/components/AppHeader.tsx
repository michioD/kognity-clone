"use client";

import React from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  BookOpen,
  Flame,
  GraduationCap,
  BarChart3,
  Award,
  MessageSquareText,
  CalendarClock,
  Moon,
  Sun,
} from "lucide-react";
import { useAppContext } from "@/lib/AppContext";
import { CostBadge } from "./CostBadge";

const NAV_ITEMS = [
  { href: "/", label: "Dashboard", icon: Flame },
  { href: "/courses/el2805", label: "EL2805", icon: BookOpen },
  { href: "/courses/sf2863", label: "SF2863", icon: BookOpen },
  { href: "/courses/computer-hardware", label: "Hardware (ISA)", icon: BookOpen },
  { href: "/socratic", label: "Lecture Room", icon: MessageSquareText },
  { href: "/ledger", label: "Conquered", icon: Award },
  { href: "/analytics", label: "Spend & Config", icon: BarChart3 },
];

export function AppHeader() {
  const pathname = usePathname();
  const { simulateDays, setSimulateDays, theme, toggleTheme } = useAppContext();

  return (
    <header className="sticky top-0 z-40 border-b border-slate-200 bg-white/95 backdrop-blur dark:border-slate-800 dark:bg-slate-900/95">
      <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 px-4 py-2.5">
        <div className="flex items-center gap-5">
          <Link href="/" className="flex items-center gap-2 font-bold text-slate-900 dark:text-slate-100 tracking-tight">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-blue-600 text-white">
              <GraduationCap className="h-5 w-5" />
            </span>
            <div className="leading-tight">
              <div className="text-sm font-extrabold">Cognity</div>
              <div className="text-[10px] font-medium text-slate-500 dark:text-slate-400">FSRS-6 · Two-Agent STEM</div>
            </div>
          </Link>

          <nav className="flex flex-wrap items-center gap-1">
            {NAV_ITEMS.map(({ href, label, icon: Icon }) => {
              const active = href === "/" ? pathname === "/" : pathname.startsWith(href);
              return (
                <Link
                  key={href}
                  href={href}
                  className={`inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium transition ${
                    active
                      ? "bg-blue-50 text-blue-700 font-semibold dark:bg-blue-950/70 dark:text-blue-300"
                      : "text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
                  }`}
                >
                  <Icon className="h-3.5 w-3.5" />
                  {label}
                </Link>
              );
            })}
          </nav>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          {/* Simulate +Days FSRS Decay Slider */}
          <div className="flex items-center gap-2 rounded-full border border-slate-200 bg-slate-50 px-3 py-1 dark:border-slate-700 dark:bg-slate-800">
            <CalendarClock className="h-3.5 w-3.5 text-indigo-600 dark:text-indigo-400" />
            <span className="text-[11px] font-medium text-slate-600 dark:text-slate-300 whitespace-nowrap">
              Simulate <strong className="font-mono text-indigo-700 dark:text-indigo-300">+{simulateDays}d</strong>
            </span>
            <input
              type="range"
              min={0}
              max={30}
              step={1}
              value={simulateDays}
              onChange={(e) => setSimulateDays(Number(e.target.value))}
              className="w-20 accent-indigo-600 cursor-pointer"
              aria-label="Simulate FSRS decay days"
            />
          </div>

          <CostBadge />

          <button
            type="button"
            onClick={toggleTheme}
            className="inline-flex h-8 w-8 items-center justify-center rounded-full border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700 transition"
            title={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
            aria-label="Toggle dark mode"
          >
            {theme === "dark" ? <Sun className="h-4 w-4 text-amber-400" /> : <Moon className="h-4 w-4" />}
          </button>
        </div>
      </div>
    </header>
  );
}
