"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { MathRenderer } from "@/components/MathRenderer";
import { TypstSheet } from "@/components/TypstSheet";
import { apiFetch } from "@/lib/api";

type Progress = { strength: number; mastery: number; assessed: number; exercises: number };
type Exercise = {
  id: number;
  course_id: number;
  course: string;
  topic: string;
  subtopic: string;
  title: string;
  statement: string;
  crop: string;
  source: string;
  document_id: number;
  page: number;
  reason: string;
  topic_progress: Progress;
  subtopic_progress: Progress;
};

function StudyProgress({ name, progress }: { name: string; progress: Progress }) {
  if (!name) return null;
  const strength = Math.round(progress.strength);
  const mastery = Math.round(progress.mastery);
  const description = progress.assessed ? `Strength ${strength}%, mastery ${mastery}%` : "Unassessed";
  return <div className="space-y-1">
    <p className="text-sm">{name} · {description}</p>
    <div className="relative h-2 rounded-full bg-[var(--subtle)]" role="img" aria-label={`${name}. ${description}`}>
      {progress.assessed > 0 && <>
        <div className="h-full rounded-full bg-emerald-500" style={{ width: `${strength}%` }} />
        <span className="absolute inset-y-0 w-1 -translate-x-1/2 rounded bg-amber-400" style={{ left: `${mastery}%` }} />
      </>}
    </div>
    <details className="text-sm text-[var(--muted)]">
      <summary className="cursor-pointer">Assessment evidence</summary>
      <p>Independent observations on {progress.assessed} of {progress.exercises} exercises. Estimates include self-reports.</p>
    </details>
  </div>;
}

const outcomes = [
  ["solved", "Solved independently"], ["partial", "Partially solved"], ["stuck", "Couldn’t solve"],
  ["assisted", "Used help"], ["unsure", "Unsure about correctness"],
] as const;

export default function StudyPage() {
  const [exercise, setExercise] = useState<Exercise | null>(null);
  const [work, setWork] = useState("");
  const [outcome, setOutcome] = useState("");
  const [requestId, setRequestId] = useState("");
  const [saved, setSaved] = useState<{ reference: string } | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const load = useCallback(async (skip = 0) => {
    setLoading(true);
    setError("");
    try {
      setExercise(await apiFetch<Exercise | null>(`/api/study/next?skip=${skip}`));
      setWork("");
      setOutcome("");
      setRequestId(globalThis.crypto?.randomUUID?.() ?? "");
      setSaved(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load an exercise");
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  async function save() {
    if (!exercise || saving) return;
    setSaving(true);
    setError("");
    try {
      const token = requestId || Array.from(crypto.getRandomValues(new Uint8Array(18)), byte => byte.toString(16).padStart(2, "0")).join("");
      setRequestId(token);
      setSaved(await apiFetch<{ reference: string }>(`/api/study/${exercise.id}/assessment`, {
        method: "POST",
        body: JSON.stringify({ request_id: token, outcome, work }),
      }));
      const updated = await apiFetch<Exercise | null>(`/api/study/next?exercise=${exercise.id}`).catch(() => null);
      if (updated) setExercise(current => current?.id === updated.id ? updated : current);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save your assessment");
    } finally {
      setSaving(false);
    }
  }

  return <div className="mx-auto max-w-3xl space-y-5">
    <Link href="/" className="text-action">Today</Link>
    <h1 className="section-title">Study</h1>
    {error && <p role="alert" className="notice error">{error}</p>}
    {loading ? <p role="status">Selecting an exercise…</p> : !exercise ? <div className="space-y-3">
      <p>{error ? "Selection is unavailable." : "There are no other exercises available."}</p>
      <button className="btn" onClick={() => void load()}>Check again</button>
      <Link href="/" className="btn">Course library</Link>
    </div> : <>
      <section className="panel space-y-3">
        <p className="text-sm text-[var(--muted)]">{exercise.course} · {exercise.reason}</p>
        <h2 className="text-xl font-semibold">{exercise.title}</h2>
        <TypstSheet key={exercise.id} endpoint={`/api/problems/${exercise.id}/typst`} label={exercise.title}
          original={exercise.crop ? `/api/uploads/${exercise.crop}` : undefined}
          onEmpty={exercise.statement ? <MathRenderer content={exercise.statement} /> : undefined} />
        {exercise.source && <p className="text-sm">
          {exercise.document_id && exercise.page ? <a target="_blank" rel="noreferrer" className="text-action" href={`/api/materials/${exercise.document_id}/media#page=${exercise.page}`}>{exercise.source}, page {exercise.page}</a> : exercise.source}
        </p>}
      </section>
      {saved ? <section className="panel space-y-3">
        <p role="status">Self-assessment saved.</p>
        {saved.reference && <details><summary>Reference solution</summary><MathRenderer content={saved.reference} /></details>}
        <button className="btn primary" onClick={() => void load(exercise.id)}>Next exercise</button>
      </section> : <section className="panel space-y-3">
        <h2 className="font-semibold">Self-assessment</h2>
        <label className="field">Your work or notes (optional)<textarea rows={4} value={work} onChange={e => setWork(e.target.value)} /></label>
        <form className="space-y-3" onSubmit={e => { e.preventDefault(); void save(); }}>
          <label className="field">Outcome<select required value={outcome} onChange={e => setOutcome(e.target.value)}>
            <option value="">Choose after attempting the exercise</option>
            {outcomes.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <div className="flex flex-wrap gap-2">
            <button type="submit" className="btn primary" disabled={!outcome || saving}>{saving ? "Saving…" : "Save self-assessment"}</button>
            <button type="button" className="btn" disabled={saving} onClick={() => void load(exercise.id)}>Skip</button>
            <Link className="btn" href={`/courses/${exercise.course_id}/problems/${exercise.id}`}>Open practice tools</Link>
          </div>
        </form>
      </section>}
      <section className="space-y-2">
        <StudyProgress name={exercise.topic} progress={exercise.topic_progress} />
        {exercise.subtopic !== exercise.topic && <StudyProgress name={exercise.subtopic} progress={exercise.subtopic_progress} />}
      </section>
    </>}
  </div>;
}
