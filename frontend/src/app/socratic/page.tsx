"use client";

import React, { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight, FileText, Loader2, MessageSquareText, Send, AlertTriangle } from "lucide-react";
import { apiFetch, CourseDetail, CourseFileOut, CourseSummary, SocraticMessageOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";
import { MathRenderer } from "@/components/MathRenderer";

export default function SocraticLectureRoomPage() {
  const { refreshUsage } = useAppContext();
  const [courses, setCourses] = useState<CourseSummary[]>([]);
  const [selectedSlug, setSelectedSlug] = useState("el2805");
  const [courseDetail, setCourseDetail] = useState<CourseDetail | null>(null);
  const [selectedTopicId, setSelectedTopicId] = useState<number | null>(null);
  const [selectedFile, setSelectedFile] = useState<CourseFileOut | null>(null);
  const [page, setPage] = useState(1);

  const [messages, setMessages] = useState<SocraticMessageOut[]>([]);
  const [input, setInput] = useState("");
  const [sending, setSending] = useState(false);

  useEffect(() => {
    apiFetch<CourseSummary[]>("/api/courses").then((list) => {
      setCourses(list);
      if (list.length > 0 && !list.some((c) => c.slug === selectedSlug)) {
        setSelectedSlug(list[0].slug);
      }
    });
  }, [selectedSlug]);

  useEffect(() => {
    if (!selectedSlug) return;
    apiFetch<CourseDetail>(`/api/courses/${selectedSlug}`).then(async (detail) => {
      setCourseDetail(detail);
      setSelectedTopicId(detail.topics[0]?.id ?? null);
      const pdfs = detail.files.filter((f) => f.file_type === "pdf");
      setSelectedFile(pdfs[0] || null);
      setPage(1);
      const hist = await apiFetch<SocraticMessageOut[]>(`/api/skills/socratic/history/${detail.id}`);
      setMessages(hist);
    });
  }, [selectedSlug]);

  const handleSend = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!courseDetail || !input.trim()) return;
    const text = input.trim();
    setInput("");
    setSending(true);
    try {
      const reply = await apiFetch<SocraticMessageOut>("/api/skills/socratic/chat", {
        method: "POST",
        body: JSON.stringify({
          course_id: courseDetail.id,
          topic_id: selectedTopicId,
          message: text,
          active_file_id: selectedFile?.id || null,
          active_page: selectedFile ? page : null,
        }),
      });
      const hist = await apiFetch<SocraticMessageOut[]>(`/api/skills/socratic/history/${courseDetail.id}`);
      setMessages(hist.length ? hist : [...messages, reply]);
      await refreshUsage();
    } catch (err) {
      alert(err instanceof Error ? err.message : "Socratic request failed");
    } finally {
      setSending(false);
    }
  };

  const pdfFiles = courseDetail?.files.filter((f) => f.file_type === "pdf") || [];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex items-center gap-2">
          <MessageSquareText className="h-5 w-5 text-blue-600 dark:text-blue-400" />
          <div>
            <h1 className="text-lg font-extrabold text-slate-900 dark:text-slate-100">Socratic Lecture Room</h1>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Implicitly cached course prefix · FTS5 passage citations · Auto-flags weak topics on the prerequisite DAG
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
          <select
            value={selectedSlug}
            onChange={(e) => setSelectedSlug(e.target.value)}
            className="rounded-lg border border-slate-300 bg-slate-50 px-3 py-1.5 font-semibold dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
          >
            {courses.map((c) => (
              <option key={c.slug} value={c.slug}>
                {c.code} — {c.title}
              </option>
            ))}
          </select>

          {courseDetail && (
            <select
              value={selectedTopicId ?? ""}
              onChange={(e) => setSelectedTopicId(e.target.value ? Number(e.target.value) : null)}
              className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
            >
              {courseDetail.topics.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.title}
                </option>
              ))}
            </select>
          )}
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
        {/* Left: Course PDF / Notes Viewer */}
        <div className="lg:col-span-6 rounded-xl border border-slate-200 bg-white overflow-hidden flex flex-col dark:border-slate-800 dark:bg-slate-900">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-slate-50 px-3 py-2 text-xs dark:border-slate-800 dark:bg-slate-800/80">
            <div className="flex items-center gap-2 min-w-0 flex-1">
              <FileText className="h-4 w-4 text-slate-500 dark:text-slate-400 shrink-0" />
              <select
                value={selectedFile?.id ?? ""}
                onChange={(e) => {
                  const found = pdfFiles.find((f) => f.id === Number(e.target.value)) || null;
                  setSelectedFile(found);
                  setPage(1);
                }}
                className="rounded border border-slate-300 bg-white px-2 py-1 text-xs truncate max-w-[260px] dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              >
                {pdfFiles.length === 0 && <option value="">No PDFs in course-dir yet</option>}
                {pdfFiles.map((f) => (
                  <option key={f.id} value={f.id}>
                    {f.relative_path} ({f.page_count}p)
                  </option>
                ))}
              </select>
            </div>

            {selectedFile && (
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  disabled={page <= 1}
                  className="rounded border border-slate-200 bg-white p-1 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <span className="font-mono text-xs dark:text-slate-300">
                  {page}/{Math.max(1, selectedFile.page_count)}
                </span>
                <button
                  type="button"
                  onClick={() => setPage((p) => Math.min(Math.max(1, selectedFile.page_count), p + 1))}
                  disabled={page >= Math.max(1, selectedFile.page_count)}
                  className="rounded border border-slate-200 bg-white p-1 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            )}
          </div>

          <div className="flex-1 bg-slate-100 p-3 flex justify-center items-start overflow-auto max-h-[650px] dark:bg-slate-950">
            {selectedFile ? (
              <img
                src={`/api/courses/files/${selectedFile.id}/page/${page}?dpi=130`}
                alt={`${selectedFile.relative_path} p.${page}`}
                className="max-w-full rounded border border-slate-300 bg-white shadow-xs dark:border-slate-700"
              />
            ) : (
              <div className="p-8 text-center text-xs text-slate-500 dark:text-slate-400">
                <p className="font-semibold text-slate-700 dark:text-slate-200 mb-2">Course Formula Sheet</p>
                <p className="font-mono whitespace-pre-wrap text-left bg-white p-4 rounded-lg border border-slate-200 dark:bg-slate-900 dark:border-slate-800 dark:text-slate-300">
                  {courseDetail?.notation_sheet}
                </p>
              </div>
            )}
          </div>
        </div>

        {/* Right: Socratic Tutor Panel */}
        <div className="lg:col-span-6 rounded-xl border border-slate-200 bg-white flex flex-col h-[700px] dark:border-slate-800 dark:bg-slate-900">
          <div className="border-b border-slate-200 bg-slate-50 px-4 py-2.5 flex items-center justify-between text-xs dark:border-slate-800 dark:bg-slate-800/80">
            <span className="font-bold text-slate-800 dark:text-slate-100">Socratic Tutor (FAST_REASONER_MODEL · low)</span>
            <span className="font-mono text-slate-500 dark:text-slate-400">skills/socratic-tutor.md</span>
          </div>

          <div className="flex-1 overflow-y-auto p-4 space-y-3">
            {messages.length === 0 && (
              <div className="rounded-xl border border-dashed border-slate-200 p-4 text-xs text-slate-500 dark:border-slate-700 dark:text-slate-400">
                Ask about any derivation, theorem, or slide on the left. The tutor will cite exact FTS5 passages and quiz you with a targeted Socratic probe.
              </div>
            )}
            {messages.map((m) => (
              <div
                key={m.id}
                className={`rounded-xl p-3.5 text-sm ${
                  m.role === "user"
                    ? "ml-8 bg-blue-600 text-white"
                    : "mr-4 border border-slate-200 bg-slate-50 text-slate-900 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-100"
                }`}
              >
                {m.role === "user" ? (
                  <p className="whitespace-pre-wrap text-xs leading-relaxed">{m.content_markdown}</p>
                ) : (
                  <div className="space-y-2">
                    <MathRenderer content={m.content_markdown} />
                    {m.citations && m.citations.length > 0 && (
                      <div className="flex flex-wrap gap-1.5 pt-2 border-t border-slate-200 dark:border-slate-700">
                        {m.citations.map((c, idx) => (
                          <span
                            key={idx}
                            className="rounded bg-white border border-slate-200 px-2 py-0.5 font-mono text-[10px] text-slate-600 dark:bg-slate-900 dark:border-slate-700 dark:text-slate-300"
                          >
                            [{c.source_file}, p.{c.page}]
                          </span>
                        ))}
                      </div>
                    )}
                    {m.flagged_weak && m.flagged_weak.length > 0 && (
                      <div className="inline-flex items-center gap-1 rounded bg-rose-100 px-2 py-0.5 text-[11px] font-semibold text-rose-800 dark:bg-rose-950/70 dark:text-rose-300">
                        <AlertTriangle className="h-3 w-3" /> Flagged weak on DAG: {m.flagged_weak.join(", ")}
                      </div>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>

          <form onSubmit={handleSend} className="border-t border-slate-200 p-3 flex gap-2 dark:border-slate-800">
            <input
              value={input}
              onChange={(e) => setInput(e.target.value)}
              placeholder="Ask a conceptual question or respond to the Socratic probe..."
              className="flex-1 rounded-lg border border-slate-300 px-3 py-2 text-xs focus:border-blue-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-500"
            />
            <button
              type="submit"
              disabled={!input.trim() || sending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-700 disabled:opacity-40"
            >
              {sending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Send className="h-3.5 w-3.5" />}
              Send
            </button>
          </form>
        </div>
      </div>
    </div>
  );
}
