"use client";

import { useState } from "react";
import Link from "next/link";
import { ChevronDown, ChevronRight, Clock3, Layers, Plus, Upload } from "lucide-react";
import { apiFetch, ProblemListItem, TopicAccordionItem } from "@/lib/api";
import { StrengthBar } from "./StrengthBar";
import { Dialog } from "./Dialog";
import { studyTime } from "./CourseArt";

interface TopicAccordionProps {
  courseId: number;
  topics: TopicAccordionItem[];
  onRefresh: () => Promise<void>;
  onUpload: (topicId: number) => void;
}

export function nextExercise(problems: ProblemListItem[]) {
  return problems.find(p => p.due_for_variant_reset || (p.failed_attempts_current && !p.conquered))
    ?? problems.find(p => !p.conquered) ?? problems[0];
}

export function TopicAccordion({ courseId, topics, onRefresh, onUpload }: TopicAccordionProps) {
  const [expanded, setExpanded] = useState<number[]>(() => {
    const saved = typeof window === "undefined" ? 0 : Number(sessionStorage.getItem("topic-" + courseId));
    const first = topics.find(t => t.id === saved) || topics[0];
    return first ? [first.id] : [];
  });
  const [creating, setCreating] = useState<"topic" | number | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [title, setTitle] = useState("");
  const kind = creating === "topic" ? "topic" : "subtopic";

  function close() {
    setCreating(null);
    setTitle("");
    setError("");
  }

  async function create(event: React.FormEvent) {
    event.preventDefault();
    if (!title.trim() || busy) return;
    setBusy(true);
    try {
      const url = creating === "topic" ? `/api/courses/${courseId}/topics` : `/api/topics/${creating}/subtopics`;
      const result = await apiFetch<{id:number}>(url, {
        method: "POST", body: JSON.stringify({ title: title.trim() })
      });
      const topicId = typeof creating === "number" ? creating : result.id;
      setExpanded(prev => prev.includes(topicId) ? prev : [...prev, topicId]);
      close();
      await onRefresh();
      requestAnimationFrame(() => document.getElementById("topic-" + topicId)?.scrollIntoView({ block: "nearest" }));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save " + kind);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <h2 className="section-title">Topics</h2>
        <button className="btn" onClick={() => setCreating("topic")}><Plus size={17} /> Add topic</button>
      </div>
      {!topics.length && <div className="panel empty">
        <Layers size={32} /><h3>Organize your first exercises</h3>
        <p>Add a topic above, then upload materials or create subtopics.</p>
      </div>}
      {topics.map((topic, i) => {
        const open = expanded.includes(topic.id);
        const heading = topic.title.replace(/^Topic\s+\d+\s*[:.\-]\s*/i, "");
        return (
          <section className="panel topic" id={"topic-" + topic.id} key={topic.id}>
            <h3>
              <button type="button" className="topic-head" aria-expanded={open} onClick={() => {
                setExpanded(open ? expanded.filter(id => id !== topic.id) : [...expanded,topic.id]);
                if (!open) sessionStorage.setItem("topic-" + courseId, String(topic.id));
              }}>
                <span className="topic-number">{i + 1}</span>
                <span className="flex-1">{heading}</span>
                <span className="flex items-center gap-1.5 text-xs font-normal text-[var(--muted)] max-sm:hidden">
                  <Clock3 size={15}/>{studyTime(topic.hours_spent)}
                </span>
                <StrengthBar masteryPct={topic.mastery_pct} compact />
                <ChevronDown size={19} className={open ? "rotate-180" : ""} />
              </button>
            </h3>
            {open && <>
              {topic.subtopics.map((sub, j) => {
                const exercise = nextExercise(sub.problems);
                const content = <>
                  <span className="subtopic-title"><span>{i + 1}.{j + 1}</span>{sub.title.replace(/^\d+\.\d+[.:]?\s+/, "")}</span>
                  <span className="text-xs text-[var(--muted)]">{sub.problems.length} {sub.problems.length === 1 ? "exercise" : "exercises"}</span>
                  <StrengthBar masteryPct={sub.mastery_pct} compact />
                  <ChevronRight className={exercise ? "" : "invisible"} size={18} />
                </>;
                return exercise ? (
                  <Link key={sub.id} href={`/courses/${courseId}/problems/${exercise.id}`} className="subtopic"
                    onClick={() => sessionStorage.setItem("topic-" + courseId, String(topic.id))}>
                    {content}
                  </Link>
                ) : <div key={sub.id} className="subtopic">{content}</div>;
              })}
              <div className="topic-actions">
                <button onClick={() => onUpload(topic.id)}><Upload size={15}/>Upload materials</button>
                <button onClick={() => setCreating(topic.id)}><Plus size={16}/>Add subtopic</button>
              </div>
            </>}
          </section>
        );
      })}
      {creating !== null && <Dialog title={"Add " + kind} busy={busy} onClose={close}>
        <form onSubmit={create} className="space-y-5">
          <label className="field">{kind === "topic" ? "Topic" : "Subtopic"} name
            <input data-focus required value={title} onChange={event => setTitle(event.target.value)} />
          </label>
          {error && <p className="notice error" role="alert">{error}</p>}
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" disabled={busy} onClick={close}>Cancel</button>
            <button className="btn primary" disabled={busy || !title.trim()}>Add {kind}</button>
          </div>
        </form>
      </Dialog>}
    </section>
  );
}
