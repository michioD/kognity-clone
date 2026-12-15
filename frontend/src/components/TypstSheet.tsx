"use client";

import React, { useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";

function detectTheme(): "dark" | "light" {
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

export function exerciseTitle(title: string): string {
  return title.replace(/ \([^()\n]+\.pdf p\.\d+\)$/i, "");
}

type SourcePDF = { id: number; name: string; page: number };

export function TypstSheet({ endpoint, label, onEmpty, original }: { endpoint: string; label: string; onEmpty?: React.ReactNode; original?: string | null }) {
  const [source, setSource] = useState("");
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
  const [pdf, setPDF] = useState<SourcePDF>();
  const [failedCrop, setFailedCrop] = useState<string>();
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
    const request = new AbortController();
    apiFetch<{ source: string; pdf?: SourcePDF }>(endpoint, { signal: request.signal }).then(data => {
      if (request.signal.aborted) return;
      setSource(data.source);
      setDraft(data.source);
      setPDF(data.pdf);
    }).catch((e: Error) => {
      if (!request.signal.aborted) setError(e.message);
    });
    return () => request.abort();
  }, [endpoint]);

  useEffect(() => {
    setImage("");
    if (!source.trim()) return;
    const request = new AbortController();
    let url = "";
    fetch("/api/typst/render", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ source, theme }),
      signal: request.signal,
    }).then(async res => {
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new Error(data.detail || "Render failed");
      }
      return res.blob();
    }).then(blob => {
      if (request.signal.aborted) return;
      url = URL.createObjectURL(blob);
      setImage(url);
      setError("");
    }).catch((e: Error) => {
      if (!request.signal.aborted) setError(e.message);
    });
    return () => {
      request.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [source, theme]);

  const save = async () => {
    try {
      await apiFetch(endpoint, { method: "PUT", body: JSON.stringify({ source: draft }) });
      setSource(draft);
      setEditing(false);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save");
    }
  };

  const crop = original && original !== failedCrop ? original : undefined;
  const showCrop = !image && crop;
  return <div className="space-y-3">
    {image ? <img src={image} alt={label} className="max-w-full" /> : showCrop ? (
      <a href={showCrop} target="_blank" rel="noreferrer" className="block max-h-[60vh] overflow-auto rounded-lg border border-[var(--line)] bg-white" aria-label={`${label} — open original crop`}>
        <img src={showCrop} alt={label} className="mx-auto block h-auto max-w-full rounded-lg" onError={() => setFailedCrop(showCrop)} />
      </a>
    ) : onEmpty}
    {(image || showCrop) && onEmpty && <details className="text-sm">
      <summary className="text-action">{showCrop ? "Extracted text" : "Text version"}</summary>
      {onEmpty}
    </details>}
    {(pdf || (image && crop)) && <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
      {pdf && <a className="text-action" target="_blank" rel="noreferrer" href={`/api/materials/${pdf.id}/media${pdf.page ? `#page=${pdf.page}` : ""}`}>
        {pdf.name}{pdf.page ? `, page ${pdf.page}` : ""}
      </a>}
      {image && crop && <a className="text-action" href={crop} target="_blank" rel="noreferrer">Original crop</a>}
    </div>}
    {error && (editing || !onEmpty && !showCrop) && <p role="alert" className="text-xs text-rose-500 whitespace-pre-wrap">{error}</p>}
    {editing ? <div className="space-y-2">
      <textarea aria-label={`${label} Typst source`} className="w-full rounded border p-2 text-sm font-mono dark:bg-slate-900" rows={6} value={draft} onChange={e => setDraft(e.target.value)} />
      <div className="flex gap-3 text-xs">
        <button type="button" onClick={save}>Save</button>
        <button type="button" onClick={() => { setDraft(source); setEditing(false); }}>Cancel</button>
      </div>
    </div> : <button type="button" className="text-xs text-blue-600 dark:text-violet-400" onClick={() => setEditing(true)}>{source ? "Edit Typst" : "Add Typst"}</button>}
  </div>;
}
