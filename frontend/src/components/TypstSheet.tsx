"use client";

import React, { useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";

export function TypstSheet({ endpoint, label, onEmpty, original }: { endpoint: string; label: string; onEmpty?: React.ReactNode; original?: string | null }) {
  const [source, setSource] = useState("");
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
  const [image, setImage] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    apiFetch<{source:string}>(endpoint).then((data) => { if (live) { setSource(data.source); setDraft(data.source); } }).catch((e) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [endpoint]);
  useEffect(() => {
    if (!source) { setImage(""); return; }
    let url = ""; let live = true;
    fetch("/api/typst/render", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({source}) })
      .then(async (res) => { if (!res.ok) { const data = await res.json(); throw new Error(data.detail || "Render failed"); } return res.blob(); })
      .then((blob) => { if (live) { url = URL.createObjectURL(blob); setImage(url); setError(""); } })
      .catch((e) => { if (live) { setImage(""); setError(e.message); } });
    return () => { live = false; if (url) URL.revokeObjectURL(url); };
  }, [source]);
  const save = async () => {
    try { await apiFetch(endpoint, {method:"PUT", body: JSON.stringify({source:draft})}); setSource(draft); setEditing(false); setError(""); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not save"); }
  };
  return <div className="space-y-2">
    {original ? <details>
      <summary className="cursor-pointer list-none">{image ? <img src={image} alt={label} className="max-w-full rounded bg-white" /> : onEmpty}
        <span className="text-xs text-blue-600">Toggle original exercise</span></summary>
      <img src={original} alt="Original exercise" className="max-h-96 bg-white" />
    </details> : image ? <img src={image} alt={label} className="max-w-full rounded bg-white" /> : onEmpty}
    {error && <p className="text-xs text-rose-600">{error}</p>}
    {editing ? <div className="space-y-2"><textarea aria-label={`${label} Typst source`} className="w-full rounded border p-2 text-sm font-mono dark:bg-slate-900" rows={6} value={draft} onChange={(e) => setDraft(e.target.value)} /><div className="flex gap-3 text-xs"><button type="button" onClick={save}>Save</button><button type="button" onClick={() => {setDraft(source); setEditing(false);}}>Cancel</button></div></div> : <button type="button" className="text-xs text-blue-600" onClick={() => setEditing(true)}>{source ? `Edit ${label}` : `Add ${label}`}</button>}
  </div>;
}
