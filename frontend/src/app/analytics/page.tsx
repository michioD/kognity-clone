"use client";

import React, { useEffect, useState } from "react";
import { BarChart3, CheckCircle2, Coins, FileCode2, Save, Settings2, Zap } from "lucide-react";
import { apiFetch, ModelSettingsOut, SkillOut } from "@/lib/api";
import { useAppContext } from "@/lib/AppContext";

export default function SpendAnalyticsPage() {
  const { usage, refreshUsage } = useAppContext();
  const [cfg, setCfg] = useState<ModelSettingsOut | null>(null);
  const [apiKeyInput, setApiKeyInput] = useState("");
  const [savedMsg, setSavedMsg] = useState<string | null>(null);

  const [skills, setSkills] = useState<SkillOut[]>([]);
  const [selectedSkill, setSelectedSkill] = useState<SkillOut | null>(null);
  const [skillContent, setSkillContent] = useState("");
  const [newSkillName, setNewSkillName] = useState("");

  useEffect(() => {
    refreshUsage();
    apiFetch<ModelSettingsOut>("/api/usage/settings").then(setCfg);
    apiFetch<SkillOut[]>("/api/skills").then((list) => {
      setSkills(list);
      if (list.length > 0) {
        setSelectedSkill(list[0]);
        setSkillContent(list[0].content);
      }
    });
  }, [refreshUsage]);

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cfg) return;
    setSavedMsg(null);
    const payload: Record<string, unknown> = {
      ocr_provider: cfg.ocr_provider,
      ollama_base_url: cfg.ollama_base_url,
      ocr_model: cfg.ocr_model,
      openai_compat_base_url: cfg.openai_compat_base_url,
      scorer_model: cfg.scorer_model,
      scorer_fallback_model: cfg.scorer_fallback_model,
      scorer_tier: cfg.scorer_tier,
      fast_reasoner_model: cfg.fast_reasoner_model,
      frontier_reasoner_model: cfg.frontier_reasoner_model,
      max_output_tokens: cfg.max_output_tokens,
    };
    if (apiKeyInput.trim()) {
      payload.gemini_api_key = apiKeyInput.trim();
    }
    const updated = await apiFetch<ModelSettingsOut>("/api/usage/settings", {
      method: "PUT",
      body: JSON.stringify(payload),
    });
    setCfg(updated);
    setApiKeyInput("");
    setSavedMsg("Model router & endpoint settings saved.");
  };

  const handleSaveSkill = async () => {
    if (!selectedSkill) return;
    const updated = await apiFetch<SkillOut>(`/api/skills/${selectedSkill.filename}`, {
      method: "PUT",
      body: JSON.stringify({ content: skillContent }),
    });
    setSkills((prev) => prev.map((s) => (s.filename === updated.filename ? updated : s)));
    setSelectedSkill(updated);
    setSavedMsg(`Saved skills/${updated.filename}`);
  };

  const handleCreateCustomSkill = async () => {
    if (!newSkillName.trim()) return;
    const fname = newSkillName.trim().endsWith(".md") ? newSkillName.trim() : `${newSkillName.trim()}.md`;
    const created = await apiFetch<SkillOut>(`/api/skills/${fname}`, {
      method: "PUT",
      body: JSON.stringify({ content: `# ${newSkillName.trim()}\n\nCustom instructions...\n` }),
    });
    setSkills((prev) => [...prev.filter((s) => s.filename !== created.filename), created]);
    setSelectedSkill(created);
    setSkillContent(created.content);
    setNewSkillName("");
  };

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-extrabold text-slate-900 dark:text-slate-100">Spend Analytics, Model Router &amp; SKILL.md</h1>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Live token telemetry from <code>api_usage_ledger</code>, implicit prefix cache-hit rate, and runtime model slot overrides.
          </p>
        </div>
      </div>

      {savedMsg && (
        <div className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-2 text-xs font-semibold text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950/60 dark:text-emerald-300">
          <CheckCircle2 className="h-4 w-4" /> {savedMsg}
        </div>
      )}

      {/* Telemetry KPI Cards */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-500 dark:text-slate-400">
            <Coins className="h-3.5 w-3.5 text-amber-600 dark:text-amber-400" /> Total API Spend
          </div>
          <div className="mt-1 font-mono text-2xl font-extrabold text-slate-900 dark:text-slate-100">
            ${(usage?.total_cost_usd || 0).toFixed(5)}
          </div>
          <div className="text-[11px] text-slate-400 dark:text-slate-500">{usage?.total_calls || 0} logged calls</div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-500 dark:text-slate-400">
            <Zap className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" /> Implicit Cache Hit Rate
          </div>
          <div className="mt-1 font-mono text-2xl font-extrabold text-emerald-700 dark:text-emerald-400">
            {Math.round((usage?.cache_hit_rate || 0) * 100)}%
          </div>
          <div className="text-[11px] text-slate-400 dark:text-slate-500">
            {(usage?.total_cached_input_tokens || 0).toLocaleString()} cached tokens
          </div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-500 dark:text-slate-400">
            <BarChart3 className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400" /> Estimated Savings
          </div>
          <div className="mt-1 font-mono text-2xl font-extrabold text-blue-700 dark:text-blue-400">
            ${(usage?.estimated_savings_usd || 0).toFixed(5)}
          </div>
          <div className="text-[11px] text-slate-400 dark:text-slate-500">95% cache + 50% flex/batch</div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
          <div className="text-xs font-semibold text-slate-500 dark:text-slate-400">Thinking + Output Tokens</div>
          <div className="mt-1 font-mono text-2xl font-extrabold text-slate-900 dark:text-slate-100">
            {((usage?.total_output_tokens || 0) + (usage?.total_thinking_tokens || 0)).toLocaleString()}
          </div>
          <div className="text-[11px] text-slate-400 dark:text-slate-500">Hard cap ≤ 16,384 / call</div>
        </div>
      </div>

      {/* Model Router Settings */}
      {cfg && (
        <form onSubmit={handleSaveSettings} className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4 dark:border-slate-800 dark:bg-slate-900">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <Settings2 className="h-4 w-4 text-blue-600 dark:text-blue-400" /> Model Router Slots &amp; Credentials
            </h2>
            <span className="font-mono text-xs text-slate-500 dark:text-slate-400">
              GEMINI_API_KEY: {cfg.gemini_api_key_set ? "Configured ✓" : "Not set"}
            </span>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">Gemini API Key (leave blank to keep)</label>
              <input
                type="password"
                value={apiKeyInput}
                onChange={(e) => setApiKeyInput(e.target.value)}
                placeholder={cfg.gemini_api_key_set ? "•••••••••••• (set)" : "AIza..."}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">OCR_MODEL (Local $0)</label>
              <input
                value={cfg.ocr_model}
                onChange={(e) => setCfg({ ...cfg, ocr_model: e.target.value })}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">OLLAMA_BASE_URL</label>
              <input
                value={cfg.ollama_base_url}
                onChange={(e) => setCfg({ ...cfg, ollama_base_url: e.target.value })}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>

            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">SCORER_MODEL (Flex/Batch 50% off)</label>
              <input
                value={cfg.scorer_model}
                onChange={(e) => setCfg({ ...cfg, scorer_model: e.target.value })}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">FAST_REASONER_MODEL (5m/10m &amp; Socratic)</label>
              <input
                value={cfg.fast_reasoner_model}
                onChange={(e) => setCfg({ ...cfg, fast_reasoner_model: e.target.value })}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <div>
              <label className="block font-semibold text-slate-700 dark:text-slate-300 mb-1">FRONTIER_REASONER_MODEL (20+m &amp; Escalations)</label>
              <input
                value={cfg.frontier_reasoner_model}
                onChange={(e) => setCfg({ ...cfg, frontier_reasoner_model: e.target.value })}
                className="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-700"
            >
              <Save className="h-3.5 w-3.5" /> Save Settings
            </button>
          </div>
        </form>
      )}

      {/* Modular SKILL.md Editor */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 space-y-3 dark:border-slate-800 dark:bg-slate-900">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100 flex items-center gap-2">
            <FileCode2 className="h-4 w-4 text-indigo-600 dark:text-indigo-400" /> Modular skills/*.md Editor
          </h2>
          <div className="flex items-center gap-2">
            <input
              value={newSkillName}
              onChange={(e) => setNewSkillName(e.target.value)}
              placeholder="custom-skill.md"
              className="rounded-lg border border-slate-300 px-2.5 py-1 text-xs font-mono dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
            />
            <button
              type="button"
              onClick={handleCreateCustomSkill}
              className="rounded-lg border border-slate-300 bg-slate-50 px-2.5 py-1 text-xs font-semibold hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            >
              + New Skill
            </button>
          </div>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {skills.map((s) => (
            <button
              key={s.filename}
              type="button"
              onClick={() => {
                setSelectedSkill(s);
                setSkillContent(s.content);
              }}
              className={`rounded-lg px-3 py-1.5 font-mono text-xs transition ${
                selectedSkill?.filename === s.filename
                  ? "bg-indigo-600 text-white font-semibold"
                  : "border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
              }`}
            >
              {s.filename}
            </button>
          ))}
        </div>

        {selectedSkill && (
          <div className="space-y-2">
            <textarea
              rows={10}
              value={skillContent}
              onChange={(e) => setSkillContent(e.target.value)}
              className="w-full rounded-xl border border-slate-300 p-3 font-mono text-xs text-slate-800 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
            />
            <div className="flex justify-end">
              <button
                type="button"
                onClick={handleSaveSkill}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-indigo-700"
              >
                <Save className="h-3.5 w-3.5" /> Save {selectedSkill.filename}
              </button>
            </div>
          </div>
        )}
      </section>

      {/* Recent API Usage Ledger */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 space-y-3 dark:border-slate-800 dark:bg-slate-900">
        <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">Recent API Usage Ledger</h2>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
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
                  <td colSpan={7} className="py-4 text-center text-slate-400 dark:text-slate-500 font-sans">
                    No API calls logged yet.
                  </td>
                </tr>
              ) : (
                usage?.recent_calls.map((c) => (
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
    </div>
  );
}
