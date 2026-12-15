export interface ProblemListItem {
  id: number;
  course_id: number;
  topic_id: number | null;
  subtopic_id: number | null;
  title: string;
  source_type: string;
  difficulty_tier: "easy" | "medium" | "hard";
  estimated_minutes: number;
  review_mode: "full" | "setup_only";
  conquered: boolean;
  earned_credit: number;
  retrievability: number;
  live_mastery: number;
  due_for_variant_reset: boolean;
  status_label: "Unseen" | "Conquered" | "Due for Variant Reset" | "In Progress";
  failed_attempts_current: number;
  active_seconds: number;
  has_figure: boolean;
  reference_status: string;
}

export interface SubtopicSummary {
  id: number;
  course_id: number;
  topic_id: number;
  slug: string;
  title: string;
  description: string;
  order_index: number;
  formula_notes: string;
  mastery_pct: number;
  strength_color: "emerald" | "amber" | "crimson";
  hours_spent: number;
  active_seconds: number;
  easy_conquered: number;
  easy_total: number;
  medium_conquered: number;
  medium_total: number;
  hard_conquered: number;
  hard_total: number;
  problems: ProblemListItem[];
}

export interface TopicAccordionItem {
  id: number;
  course_id: number;
  slug: string;
  title: string;
  description: string;
  order_index: number;
  mastery_pct: number;
  strength_color: "emerald" | "amber" | "crimson";
  hours_spent: number;
  easy_conquered: number;
  easy_total: number;
  medium_conquered: number;
  medium_total: number;
  hard_conquered: number;
  hard_total: number;
  subtopics: SubtopicSummary[];
}

export interface CourseSummary {
  quick_practice_points: number;
  exam_date?: string;
  id: number;
  slug: string;
  code: string;
  title: string;
  description: string;
  source_folder: string;
  mastery_pct: number;
  strength_color: "emerald" | "amber" | "crimson";
  hours_spent: number;
  file_count: number;
  problem_count: number;
  easy_conquered: number;
  easy_total: number;
  medium_conquered: number;
  medium_total: number;
  hard_conquered: number;
  hard_total: number;
}

export interface CourseDocumentOut {
  sha256?: string;
  id: number;
  course_id: number;
  relative_path: string;
  file_type: string;
  page_count: number;
  size_bytes: number;
  toc: Array<{ title: string; start_page: number; end_page: number }>;
  ingested_at: string;
}

export interface CourseAccordionDetail extends CourseSummary {
  notation_sheet: string;
  topics: TopicAccordionItem[];
  documents: CourseDocumentOut[];
}

export interface KeyWordKC {
  kc_id: number;
  slug: string;
  name: string;
  description: string;
  notation: string;
  role: string;
  mastery_score: number;
}

export interface AssignedReadingOut {
  id: number;
  doc_id: number;
  label: string;
  reading_type: string;
  start_page: number | null;
  end_page: number | null;
  start_sec: number | null;
  end_sec: number | null;
  source_file: string;
  url: string;
}

export interface ProblemDetailOut {
  id: number;
  course_id: number;
  course_code: string;
  course_title: string;
  topic_id: number | null;
  topic_title: string | null;
  subtopic_id: number | null;
  subtopic_title: string | null;
  source_type: string;
  title: string;
  crop_image_url: string | null;
  has_figure: boolean;
  problem_markdown: string;
  ocr_status: string;
  chapter_notation: string;
  difficulty_tier: "easy" | "medium" | "hard";
  estimated_minutes: number;
  review_mode: "full" | "setup_only";
  difficulty_elo: number;
  exam_points: number | null;
  has_deterministic_grader: boolean;
  earned_credit: number;
  retrievability: number;
  live_mastery: number;
  conquered: boolean;
  failed_attempts_current: number;
  hints_used_current: number;
  steps_revealed_current: number;
  solution_revealed: boolean;
  hint_gate_unlocked: boolean;
  hint_tiers_unlocked: number;
  active_variant_index: number;
  variant_banner: string | null;
  active_seconds: number;
  reference_status: string;
  reference_sympy_verified: boolean;
  key_words: KeyWordKC[];
  assigned_readings: AssignedReadingOut[];
  prev_problem_id: number | null;
  next_problem_id: number | null;
  subtopic_problems: ProblemListItem[];
  revealed_steps: Array<{ index: number; title: string; content_markdown: string }>;
}

export interface PipelineStep {
  step: string;
  status: string;
  model?: string;
  thinking_level?: string;
  cost_usd?: number;
  latency_ms?: number;
  verdict?: string;
  score?: number;
  method?: string;
  reason?: string;
  sympy_verified?: boolean;
  escalated?: boolean;
}

export interface ReferenceSolutionOut {
  id: number;
  problem_id: number;
  variant_id: number;
  status: string;
  model_used: string;
  thinking_level: string;
  escalated: boolean;
  escalation_reason: string | null;
  solution_markdown: string;
  steps: Array<{ index: number; title: string; content_markdown: string }>;
  final_answer: string;
  acceptable_equivalents: string[];
  rubric: Array<{ id?: string; description?: string; weight?: number; is_setup?: boolean }>;
  sympy_code: string;
  sympy_verified: boolean;
  sympy_stdout: string;
  sympy_error: string;
  total_cost_usd: number;
  latency_ms: number;
  completed_at: string | null;
}

export interface AttemptOut {
  id: number;
  problem_id: number;
  variant_id: number;
  course_id: number;
  subtopic_id: number | null;
  attempt_number: number;
  review_mode: string;
  submission_mode: string;
  user_answer_text: string;
  uploaded_image_url: string | null;
  transcription_markdown: string | null;
  transcription_confirmed: boolean;
  active_seconds: number;
  status: string;
  verdict: string | null;
  score: number;
  is_correct: boolean;
  rubric_breakdown: Array<{ milestone_id?: string; awarded?: number; max_weight?: number; note?: string }>;
  error_location: string | null;
  feedback_markdown: string;
  socratic_hint: string | null;
  failed_kc_ids: string[];
  grader_model: string;
  agent2_completed_at: string | null;
  agent1_started_at: string | null;
  agent1_completed_at: string | null;
  pipeline_trace: PipelineStep[];
  total_cost_usd: number;
  latency_ms: number;
  created_at: string;
  hint_gate_unlocked: boolean;
  hint_tiers_unlocked: number;
  reference_solution: ReferenceSolutionOut | null;
}

export interface RemediationItem {
  problem_id: number;
  title: string;
  difficulty_tier: string;
  estimated_minutes: number;
  subtopic_id: number | null;
  subtopic_title: string | null;
  conquered: boolean;
  priority_score: number;
  shared_kcs: string[];
  shared_kc_slugs: string[];
  readings: Array<{ doc_id: number; label: string; reading_type: string; start_page?: number; end_page?: number }>;
}

export interface UsageSummaryOut {
  monthly_budget_usd: number;
  monthly_estimated_and_reserved_usd: number;
  monthly_remaining_usd: number;
  total_cost_usd: number;
  total_calls: number;
  total_input_tokens: number;
  total_cached_input_tokens: number;
  total_output_tokens: number;
  total_thinking_tokens: number;
  cache_hit_rate: number;
  estimated_savings_usd: number;
  by_model: Array<{
    model: string;
    calls: number;
    input_tokens: number;
    cached_input_tokens: number;
    output_tokens: number;
    cost_usd: number;
  }>;
  by_task: Array<{ task_type: string; calls: number; cost_usd: number }>;
  recent_calls: Array<{
    id: number;
    task_type: string;
    model: string;
    tier: string;
    thinking_level: string;
    input_tokens: number;
    cached_input_tokens: number;
    output_tokens: number;
    thinking_tokens: number;
    cost_usd: number;
    latency_ms: number;
    created_at: string | null;
  }>;
}

export interface ModelSettingsOut {
  ocr_provider: string;
  ollama_base_url: string;
  ocr_model: string;
  openai_compat_base_url: string;
  solution_model: string;
  solution_thinking_level: string;
  escalate_on_sympy_fail: boolean;
  socratic_hint_model: string;
  socratic_hint_thinking_level: string;
  grader_standard_model: string;
  grader_hard_model: string;
  transcriber_model: string;
  scorer_model: string;
  scorer_fallback_model: string;
  scorer_tier: string;
  max_output_tokens: number;
  gemini_api_key_set: boolean;
  course_dir: string;
}

export interface SkillOut {
  name: string;
  filename: string;
  content: string;
  builtin: boolean;
}

export interface SocraticMessageOut {
  id: number;
  course_id: number;
  subtopic_id: number | null;
  problem_id: number | null;
  role: "user" | "assistant";
  content_markdown: string;
  citations: Array<{ source_file: string; page: number; excerpt: string }>;
  flagged_kc_slugs: string[];
  cost_usd: number;
  created_at: string;
}

export async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...(init?.headers || {}),
    },
    cache: "no-store",
  });
  if (!res.ok) {
    let detail = `Request failed (${res.status})`;
    try {
      const err = await res.json();
      if (err?.detail) detail = typeof err.detail === "string" ? err.detail : JSON.stringify(err.detail);
    } catch {
      // ignore
    }
    throw new Error(detail);
  }
  return res.json() as Promise<T>;
}

export async function consumeSseStream(
  url: string,
  body: Record<string, unknown>,
  onEvent: (evt: Record<string, unknown>) => void
): Promise<void> {
  const res = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok || !res.body) {
    let detail = `SSE failed (${res.status})`;
    try {
      const err = await res.json();
      if (err?.detail) detail = String(err.detail);
    } catch {
      // ignore
    }
    throw new Error(detail);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const parts = buffer.split("\n\n");
    buffer = parts.pop() || "";
    for (const part of parts) {
      for (const line of part.split("\n")) {
        if (line.startsWith("data: ")) {
          try {
            onEvent(JSON.parse(line.slice(6)));
          } catch {
            // ignore partial JSON
          }
        }
      }
    }
  }
}
