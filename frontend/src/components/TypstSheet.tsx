"use client";

import React, { useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";

function detectTheme(): "dark" | "light" {
  if (typeof document === "undefined") return "light";
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

export function TypstSheet({ endpoint, label, onEmpty, original }: { endpoint: string; label: string; onEmpty?: React.ReactNode; original?: string | null }) {
  const [source, setSource] = useState("");
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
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
    let live = true;
    apiFetch<{source:string}>(endpoint).then((data) => { if (live) { setSource(data.source); setDraft(data.source); } }).catch((e) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [endpoint]);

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
    {original ? <details>
      <summary className="cursor-pointer list-none">{image ? <img src={image} alt={label} className="max-w-full" /> : onEmpty}
        <span className="text-xs text-blue-600 dark:text-violet-400">Toggle original exercise</span></summary>
      <img src={original} alt="Original exercise" className="mt-2 max-h-96 rounded bg-white p-1" />
    </details> : image ? <img src={image} alt={label} className="max-w-full" /> : onEmpty}
    {error && <p className="text-xs text-rose-500 whitespace-pre-wrap">{error}</p>}
    {editing ? <div className="space-y-2"><textarea aria-label={`${label} Typst source`} className="w-full rounded border p-2 text-sm font-mono dark:bg-slate-900" rows={6} value={draft} onChange={(e) => setDraft(e.target.value)} /><div className="flex gap-3 text-xs"><button type="button" onClick={save}>Save</button><button type="button" onClick={() => {setDraft(source); setEditing(false);}}>Cancel</button></div></div> : <button type="button" className="text-xs text-blue-600 dark:text-violet-400" onClick={() => setEditing(true)}>{source ? `Edit ${label}` : `Add ${label}`}</button>}
  </div>;
}
