"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  LibraryBig, ChartNoAxesColumn, CalendarClock, Moon, Sun, FolderSync,
  FileCode2, Settings2, Settings, Loader2,
} from "lucide-react";
import { useAppContext } from "@/lib/AppContext";
import { apiFetch } from "@/lib/api";
import { CostBadge } from "./CostBadge";

const links = [
  { href: "/", label: "Courses", icon: LibraryBig },
  { href: "/analytics", label: "Analytics", icon: ChartNoAxesColumn },
];

export function AppHeader() {
  const pathname = usePathname();
  const { simulateDays, setSimulateDays, theme, toggleTheme, triggerSyncNotice, syncNotice } = useAppContext();
  const [open, setOpen] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState("");
  const dropdown = useRef<HTMLDivElement>(null);
  const toggle = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    setOpen(false);
  }, [pathname]);

  useEffect(() => {
    if (!open) return;
    function dismiss(event: Event) {
      if (!dropdown.current?.contains(event.target as Node)) setOpen(false);
    }
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setOpen(false);
        toggle.current?.focus();
      }
    }
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("focusin", dismiss);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("focusin", dismiss);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  async function resync() {
    setSyncing(true);
    setError("");
    try {
      const res = await apiFetch<{ courses_synced: number; files_added: number; crops_created: number }>(
        "/api/sync/resync", { method: "POST" }
      );
      triggerSyncNotice(`Synced ${res.courses_synced} courses, added ${res.files_added} files and ${res.crops_created} crops.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Sync failed");
    } finally {
      setSyncing(false);
    }
  }

  return (
    <header className="site-header">
      <div className="frame topbar">
        <Link href="/" className="brand" aria-label="Cognity home">
          <img width="34" height="34" alt="" src="/icon.svg" />
          <span>Cognity</span>
        </Link>
        <nav aria-label="Main navigation">
          {links.map(({ href, label, icon: Icon }) => {
            const active = href === "/" ? pathname === "/" || pathname.startsWith("/courses") : pathname.startsWith(href);
            return <Link key={href} href={href} aria-current={active ? "page" : undefined} aria-label={label}>
              <Icon size={18} /><span>{label}</span>
            </Link>;
          })}
        </nav>
        <div className="ml-auto flex items-center gap-1">
          <CostBadge />
          <button type="button" onClick={toggleTheme} className="icon-btn"
            title={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"} aria-label="Toggle dark mode">
            {theme === "dark" ? <Sun size={20} /> : <Moon size={20} />}
          </button>
          <div className="relative" ref={dropdown}>
            <button type="button" ref={toggle} onClick={() => setOpen(!open)}
              aria-expanded={open} aria-label="Settings" title="Settings" className="icon-btn">
              <Settings size={20} />
              {simulateDays > 0 && <span className="simulation">+{simulateDays}d</span>}
            </button>
            {open && <div className="popover absolute right-0 mt-3 w-72">
              <Link href="/analytics?tab=settings" onClick={() => setOpen(false)}><Settings2 size={17} /> Model settings</Link>
              <Link href="/analytics?tab=skills" onClick={() => setOpen(false)}><FileCode2 size={17} /> Manage skills</Link>
              <button onClick={resync} disabled={syncing}>
                {syncing ? <Loader2 className="animate-spin" size={17} /> : <FolderSync size={17} />}
                Sync course folder
              </button>
              {(error || syncNotice) && <p role="status" className="px-3 py-1 text-xs">{error || syncNotice}</p>}
              <label className="mt-2 block border-t border-slate-200 p-3 pb-1 dark:border-slate-800">
                <span className="flex items-center gap-2"><CalendarClock size={17} /> Simulate decay <b className="ml-auto">+{simulateDays}d</b></span>
                <input type="range" min={0} max={30} step={1} value={simulateDays}
                  onChange={e => setSimulateDays(Number(e.target.value))} className="mt-3 w-full" aria-label="Simulate FSRS decay days" />
              </label>
            </div>}
          </div>
        </div>
      </div>
    </header>
  );
}
