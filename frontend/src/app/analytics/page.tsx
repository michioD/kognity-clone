"use client";

import { Suspense, useState, useEffect, type FormEvent } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { BarChart3, CheckCircle2, Coins, FileCode2, Save, Settings2, Zap, Plus, Activity } from "lucide-react";
import { apiFetch, ModelSettingsOut, SkillOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";

const tabs = [
  { href: "/analytics", name: "Usage", icon: BarChart3, key: "usage" },
  { href: "/analytics?tab=settings", name: "Model settings", icon: Settings2, key: "settings" },
  { href: "/analytics?tab=skills", name: "Skills", icon: FileCode2, key: "skills" },
];

const thinking = ["low", "medium", "high"];
type Field = [keyof ModelSettingsOut, string, string[]?];
const modelFields: Field[] = [
  ["ocr_model", "OCR model"],
  ["ollama_base_url", "Ollama base URL"],
  ["solution_model", "Solution model"],
  ["solution_thinking_level", "Solution thinking level", thinking],
  ["socratic_hint_model", "Hint model"],
  ["socratic_hint_thinking_level", "Hint thinking level", thinking],
  ["transcriber_model", "Handwriting transcription"],
  ["grader_standard_model", "Standard grader"],
  ["grader_hard_model", "Hard exercise grader"],
  ["scorer_model", "Scoring model"],
  ["scorer_fallback_model", "Fallback scoring model"],
  ["scorer_tier", "Scoring tier", ["flex", "batch", "standard"]],
];

export default function SpendAnalyticsPage() {
  return <Suspense fallback={<p>Loading analytics…</p>}><Analytics /></Suspense>;
}

function Analytics() {
  const params = useSearchParams();
  const tab = tabs.find(item => item.key === params.get("tab"))?.key || "usage";
  const { usage, refreshUsage } = useAppContext();
  const [cfg, setCfg] = useState<ModelSettingsOut | null>(null);
  const [apiKeyInput, setApiKeyInput] = useState("");
  const [saved, setSaved] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [skills, setSkills] = useState<SkillOut[] | null>(null);
  const [selected, setSelected] = useState("");
  const [content, setContent] = useState("");
  const [newName, setNewName] = useState("");

  useEffect(() => {
    let live = true;
    setError("");
    setSaved("");
    async function load() {
      if (tab === "usage") await refreshUsage();
      if (tab === "settings" && !cfg) {
        const data = await apiFetch<ModelSettingsOut>("/api/usage/settings");
        if (live) setCfg(data);
      }
      if (tab === "skills" && !skills) {
        const list = await apiFetch<SkillOut[]>("/api/skills");
        if (!live) return;
        setSkills(list || []);
        setSelected(list?.[0]?.filename || "");
        setContent(list?.[0]?.content || "");
      }
    }
    load().catch(e => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [tab, refreshUsage]);

  async function save(action: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setSaved("");
    setError("");
    try { await action(); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not save changes."); }
    finally { setBusy(false); }
  }

  function saveSettings(event: FormEvent) {
    event.preventDefault();
    if (!cfg) return;
    const { gemini_api_key_set, course_dir, ...settings } = cfg;
    save(async () => {
      const updated = await apiFetch<ModelSettingsOut>("/api/usage/settings", {
        method: "PUT", body: JSON.stringify({ ...settings, gemini_api_key: apiKeyInput.trim() || undefined }),
      });
      setCfg(updated);
      setApiKeyInput("");
      setSaved("Model settings saved.");
    });
  }

  function saveSkill(create: boolean) {
    const name = newName.trim().replace(/\.md$/, "");
    const filename = create ? name + ".md" : selected;
    save(async () => {
      if (create && (!name || skills?.some(skill => skill.filename === filename))) {
        throw new Error("Choose a new skill name.");
      }
      const updated = await apiFetch<SkillOut>("/api/skills/" + encodeURIComponent(filename), {
        method: "PUT", body: JSON.stringify({ content: create ? "# " + name + "\n\nCustom instructions...\n" : content }),
      });
      setSkills(prev => create ? [...(prev || []), updated] : (prev || []).map(s => s.filename === filename ? updated : s));
      setSelected(updated.filename);
      setContent(updated.content);
      if (create) setNewName("");
      setSaved("Saved " + updated.filename);
    });
  }

  const metrics = [
    { icon: Coins, label: "API budget remaining", value: usage ? `$${usage.monthly_remaining_usd.toFixed(2)}` : "–", note: usage ? `of $${usage.monthly_budget_usd.toFixed(2)} this month` : "UTC calendar month" },
    { icon: Zap, label: "Cache hit rate", value: Math.round((usage?.cache_hit_rate || 0) * 100) + "%", note: (usage?.total_cached_input_tokens || 0).toLocaleString() + " cached tokens" },
    { icon: BarChart3, label: "Estimated savings", value: "$" + usage?.estimated_savings_usd.toFixed(5), note: "Caching and batch discounts" },
    { icon: Activity, label: "Output tokens", value: ((usage?.total_output_tokens || 0) + (usage?.total_thinking_tokens || 0)).toLocaleString(), note: "Includes thinking tokens" },
  ];

  return (
    <div className="analytics space-y-6">
      <h1 className="text-3xl font-semibold tracking-tight">Analytics &amp; settings</h1>
      <nav className="tabs" aria-label="Analytics and settings">
        {tabs.map(({ href, key, icon: Icon, name }) => <Link key={key} href={href} aria-current={tab === key ? "page" : undefined}>
          <Icon size={17} />{name}
        </Link>)}
      </nav>
      {saved && <p role="status" className="notice"><CheckCircle2 size={16}/>{saved}</p>}
      {error && <p className="notice error" role="alert">{error}</p>}
      {tab === "settings" && cfg && (
        <form onSubmit={saveSettings} className="panel space-y-5 p-5 sm:p-7">
          <h2>Models and credentials</h2>
          <fieldset className="grid gap-5 md:grid-cols-2 lg:grid-cols-3" disabled={busy}>
            <label className="field">Gemini API key
              <input type="password" autoComplete="new-password" value={apiKeyInput} onChange={e => setApiKeyInput(e.target.value)}
                placeholder={cfg.gemini_api_key_set ? "Configured · Leave blank to keep" : "Enter API key"} />
            </label>
            {modelFields.map(([key, label, options]) => {
              const props = { value: String(cfg[key]), onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
                setCfg({ ...cfg, [key]: e.target.value }) };
              return <label className="field" key={key}>{label}
                {options ? <select {...props}>{options.map(option => <option key={option}>{option}</option>)}</select>
                  : <input {...props} />}
              </label>;
            })}
            <label className="field">Maximum output tokens
              <input type="number" min={256} max={16384} required value={cfg.max_output_tokens}
                onChange={e => setCfg({ ...cfg, max_output_tokens: Number(e.target.value) })} />
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={cfg.escalate_on_sympy_fail}
                onChange={e => setCfg({ ...cfg, escalate_on_sympy_fail: e.target.checked })} />
              Retry with high thinking if SymPy fails
            </label>
          </fieldset>
          <div className="flex justify-end"><button className="btn primary" disabled={busy}><Save size={16}/> Save settings</button></div>
        </form>
      )}
      {tab === "skills" && skills && (
        <section className="panel space-y-5 p-5 sm:p-7">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2>Skill instructions</h2>
            <form className="flex flex-wrap items-center gap-2" onSubmit={e => { e.preventDefault(); saveSkill(true); }}>
              <label className="field min-w-0 flex-1">
                <input aria-label="New skill filename" placeholder="custom-skill.md" value={newName} disabled={busy}
                  onChange={e => setNewName(e.target.value)} />
              </label>
              <button className="btn" disabled={busy || !newName.trim()}><Plus size={16} /> New skill</button>
            </form>
          </div>
          <div className="flex flex-wrap gap-2">
            {skills.map(s => <button key={s.filename} disabled={busy} className={selected === s.filename ? "study-tag" : "btn"}
              aria-pressed={selected === s.filename} onClick={() => { setSelected(s.filename); setContent(s.content); setSaved(""); }}>
              {s.filename}
            </button>)}
          </div>
          {selected && <>
            <label className="field"><textarea aria-label={selected} className="font-mono" rows={14} value={content}
              disabled={busy} onChange={e => setContent(e.target.value)} /></label>
            <div className="flex justify-end"><button className="btn primary" disabled={busy} onClick={() => saveSkill(false)}>
              <Save size={16} /> Save skill
            </button></div>
          </>}
        </section>
      )}
      {tab === "usage" && <>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4 lg:gap-5">
          {metrics.map(({label, icon: Icon, value, note}) => <section key={label} className="panel metric">
            <p><Icon size={17}/>{label}</p>
            <strong>{usage ? value : "—"}</strong>
            <span>{usage ? note : "Waiting for data"}</span>
          </section>)}
        </div>
        <section className="panel space-y-4 p-5">
          <h2>Recent API calls</h2>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs min-w-[790px]">
            <thead>
              <tr className="border-b border-slate-200 text-slate-500 dark:border-slate-800 dark:text-slate-400">
                <th className="py-2 pr-3">Task</th>
                <th className="py-2 pr-3">Model</th>
                <th className="py-2 pr-3">Tier / Think</th>
                <th className="py-2 pr-3">Input (Cached)</th>
                <th className="py-2 pr-3">Output / Think</th>
                <th className="py-2 pr-3">Cost USD</th>
                <th className="py-2">Latency</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 font-mono dark:divide-slate-800">
              {(usage?.recent_calls || []).length === 0 ? (
                <tr>
                  <td colSpan={7} className="py-12 text-center text-[var(--muted)] font-sans">
                    No API calls logged yet.
                  </td>
                </tr>
              ) : (
                usage?.recent_calls?.map((c) => (
                  <tr key={c.id}>
                    <td className="py-2 pr-3 text-slate-800 dark:text-slate-200">{c.task_type}</td>
                    <td className="py-2 pr-3 text-slate-700 dark:text-slate-300">{c.model}</td>
                    <td className="py-2 pr-3 text-slate-600 dark:text-slate-400">
                      {c.tier} / {c.thinking_level}
                    </td>
                    <td className="py-2 pr-3 text-slate-600 dark:text-slate-400">
                      {c.input_tokens} ({c.cached_input_tokens})
                    </td>
                    <td className="py-2 pr-3 text-slate-600 dark:text-slate-400">
                      {c.output_tokens} / {c.thinking_tokens}
                    </td>
                    <td className="py-2 pr-3 font-semibold text-slate-900 dark:text-slate-100">${c.cost_usd.toFixed(5)}</td>
                    <td className="py-2 text-slate-500 dark:text-slate-400">{c.latency_ms}ms</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
        </section>
      </>}
    </div>
  );
}
