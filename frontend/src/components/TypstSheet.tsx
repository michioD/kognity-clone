"use client";

import React, { useEffect, useState } from "react";
import { X } from "lucide-react";
import { apiFetch } from "@/lib/api";

function detectTheme(): "dark" | "light" {
  if (typeof document === "undefined") return "light";
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

export function TypstSheet({ endpoint, label, onEmpty, original }: { endpoint: string; label: string; onEmpty?: React.ReactNode; original?: string | null }) {
  const [source, setSource] = useState("");
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
  const [showOriginal, setShowOriginal] = useState(false);
  const [image, setImage] = useState("");
  const [error, setError] = useState("");
  const [theme, setTheme] = useState<"dark" | "light">("light");

  useEffect(() => {
    setTheme(detectTheme());
    const obs = new MutationObserver(() => setTheme(detectTheme()));
    obs.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    return () => obs.disconnect();
  }, []);

  useEffect(() => {
    setShowOriginal(false);
    let live = true;
    apiFetch<{source:string}>(endpoint).then((data) => { if (live) { setSource(data.source); setDraft(data.source); } }).catch((e) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [endpoint]);

  useEffect(() => {
    if (!showOriginal) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setShowOriginal(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [showOriginal]);

  useEffect(() => {
    if (!source) { setImage(""); setError(""); return; }
    let url = ""; let live = true;
    fetch("/api/typst/render", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ source, theme }) })
      .then(async (res) => { if (!res.ok) { const data = await res.json().catch(() => ({})); throw new Error(data.detail || "Render failed"); } return res.blob(); })
      .then((blob) => { if (live) { url = URL.createObjectURL(blob); setImage(url); setError(""); } })
      .catch((e) => { if (live) { setImage(""); setError(e.message); } });
    return () => { live = false; if (url) URL.revokeObjectURL(url); };
  }, [source, theme]);

  const save = async () => {
    try { await apiFetch(endpoint, {method:"PUT", body: JSON.stringify({source:draft})}); setSource(draft); setEditing(false); setError(""); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not save"); }
  };

  return <div className="space-y-2">
    {image ? <img src={image} alt={label} className="max-w-full" /> : onEmpty}
    {original && (
      <div>
        <button
          type="button"
          onClick={() => setShowOriginal((v) => !v)}
          className="text-xs text-blue-600 dark:text-violet-400 hover:underline"
        >
          Toggle original exercise
        </button>
      </div>
    )}
    {original && showOriginal && (
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Original exercise"
        onClick={() => setShowOriginal(false)}
        className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-4 backdrop-blur-xs"
      >
        <div
          onClick={(e) => e.stopPropagation()}
          className="relative flex flex-col items-end gap-2 rounded-xl border border-slate-700/60 bg-slate-900/95 p-3 shadow-2xl"
        >
          <div className="flex w-full items-center justify-between gap-4 px-1 text-xs text-slate-300">
            <span>Original exercise · Esc to close</span>
            <button
              type="button"
              onClick={() => setShowOriginal(false)}
              aria-label="Close original exercise"
              className="rounded p-1 text-slate-300 hover:bg-slate-800 hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <img
            src={original}
            alt="Original exercise"
            className="max-h-[85vh] max-w-[90vw] w-auto rounded bg-white p-1.5 object-contain"
          />
        </div>
      </div>
    )}
    {error && <p className="text-xs text-rose-500 whitespace-pre-wrap">{error}</p>}
    {editing ? <div className="space-y-2"><textarea aria-label={`${label} Typst source`} className="w-full rounded border p-2 text-sm font-mono dark:bg-slate-900" rows={6} value={draft} onChange={(e) => setDraft(e.target.value)} /><div className="flex gap-3 text-xs"><button type="button" onClick={save}>Save</button><button type="button" onClick={() => {setDraft(source); setEditing(false);}}>Cancel</button></div></div> : <button type="button" className="text-xs text-blue-600 dark:text-violet-400" onClick={() => setEditing(true)}>{source ? `Edit ${label}` : `Add ${label}`}</button>}
  </div>;
}
