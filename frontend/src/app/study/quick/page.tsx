"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { MathRenderer } from "@/components/MathRenderer";
import { apiFetch } from "@/lib/api";

type Course = "" | "is1200" | "el2805";
type Question = { id: string; course: Exclude<Course, "">; prompt: string; choices: string[] };
type Answer = { correct: boolean; correct_choice: number; explanation: string; mastery_points: number; next: Question | null };

const courses = {
  "": "All topics",
  is1200: "Computer Hardware",
  el2805: "Reinforcement Learning",
};

export default function QuickPracticePage() {
  const [course, setCourse] = useState<Course>("");
  const [question, setQuestion] = useState<Question | null>(null);
  const [chosen, setChosen] = useState<number | null>(null);
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const requestId = useRef("");
  const recent = useRef<string[]>([]);
  const heading = useRef<HTMLHeadingElement>(null);

  const show = useCallback((card: Question | null) => {
    setQuestion(card);
    setChosen(null);
    setAnswer(null);
    requestId.current = crypto.randomUUID();
  }, []);

  const load = useCallback(async (filter: Course) => {
    setLoading(true);
    setError("");
    try {
      const query = new URLSearchParams({ course: filter, skip: recent.current.join(",") });
      show(await apiFetch<Question | null>(`/api/study/quick?${query}`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load a question");
    } finally {
      setLoading(false);
    }
  }, [show]);

  useEffect(() => { void load(""); }, [load]);

  function remember(id: string) {
    recent.current = [...recent.current, id].slice(-8);
  }

  async function submit(choice: number) {
    if (!question || saving || answer || chosen !== null && chosen !== choice) return;
    setSaving(true);
    setError("");
    setChosen(choice);
    try {
      const result = await apiFetch<Answer>("/api/study/quick", {
        method: "POST",
        body: JSON.stringify({ id: question.id, request_id: requestId.current, choice, course, skip: recent.current.join(",") }),
      });
      setAnswer(result);
      remember(question.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save your answer");
    } finally {
      setSaving(false);
    }
  }

  function advance() {
    if (answer?.next) {
      show(answer.next);
    } else {
      if (question && !answer) remember(question.id);
      void load(course);
    }
    heading.current?.focus();
  }

  return <section className="mx-auto max-w-lg space-y-4 pb-6">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Link href="/" className="text-action">Today</Link>
      <Link href="/study" className="text-action">Open-ended study</Link>
    </div>
    <div className="flex flex-wrap items-end justify-between gap-3">
      <h1 className="section-title scroll-mt-24" ref={heading} tabIndex={-1}>Quick practice</h1>
      <label className="field min-w-36">
        <span className="sr-only">Course</span>
        <select value={course} disabled={loading || saving} onChange={event => {
          const filter = event.target.value as Course;
          setCourse(filter);
          show(null);
          void load(filter);
        }}>
          {Object.entries(courses).map(([id, name]) => <option value={id} key={id}>{name}</option>)}
        </select>
      </label>
    </div>
    {error && <p role="alert" className="notice error">{error}</p>}
    {loading ? <p role="status">Loading a question…</p> : question ? <>
      <article className="panel space-y-4 p-4 sm:p-6" aria-busy={saving}>
        <p className="text-sm font-medium text-[var(--muted)]">Easy · {courses[question.course]}</p>
        <div className="quick-prompt"><MathRenderer content={question.prompt} /></div>
        <div className="quick-choices grid gap-2" role="group" aria-label="Answer choices">
          {question.choices.map((choice, index) => {
            const correct = answer?.correct_choice === index;
            const wrong = answer && chosen === index && !correct;
            return <button key={choice} type="button" aria-pressed={chosen === index}
              disabled={saving || !!answer || chosen !== null && chosen !== index}
              onClick={() => void submit(index)}
              className={`flex min-h-14 w-full items-center gap-3 rounded-xl border px-3 py-2.5 text-left text-base ${correct ? "border-emerald-500 bg-emerald-500/10" : wrong ? "border-rose-500 bg-rose-500/10" : "border-[var(--line)] bg-[var(--bg)] enabled:hover:border-[var(--accent)]"}`}>
              <span aria-hidden="true" className="grid size-8 shrink-0 place-items-center rounded-lg border border-[var(--line)] text-sm text-[var(--muted)]">{"ABCD"[index]}</span>
              <span className="min-w-0 flex-1 wrap-anywhere">{choice}</span>
              {correct && <span className="text-sm font-semibold text-emerald-700 dark:text-emerald-300">Correct answer</span>}
              {wrong && <span className="text-sm font-semibold text-rose-700 dark:text-rose-300">Your choice</span>}
            </button>;
          })}
        </div>
        {answer && <div role="status" className="rounded-xl bg-[var(--subtle)] px-4 py-3">
          <p className="font-semibold">{answer.correct ? "Correct" : "Review this idea"}</p>
          <MathRenderer content={answer.explanation} />
          <p className="mt-2 text-sm text-[var(--muted)]">Quick Practice mastery · {Number(answer.mastery_points.toFixed(2))} / 5 pts</p>
        </div>}
      </article>
      <div className="sticky bottom-2 z-10 rounded-xl bg-[var(--bg)] p-2 pb-[max(.5rem,env(safe-area-inset-bottom))]">
        {answer ? <button className="btn primary min-h-12 w-full" onClick={advance}>Next question <span aria-hidden="true">↓</span></button>
          : <button className="btn min-h-12 w-full" disabled={saving} onClick={advance}>{saving ? "Checking…" : "Skip question"}</button>}
      </div>
    </> : <button className="btn" onClick={() => void load(course)}>Try again</button>}
  </section>;
}
