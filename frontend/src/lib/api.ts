export interface TopicSummary {
  id: number;
  course_id: number;
  slug: string;
  title: string;
  description: string;
  order_index: number;
  prereq_slugs: string[];
  formula_notes: string;
  fsrs_difficulty: number;
  fsrs_stability: number;
  fsrs_last_reviewed_at: string | null;
  fsrs_reps: number;
  fsrs_lapses: number;
  flagged_weak: boolean;
  retrievability: number;
  strength_color: "emerald" | "amber" | "crimson";
  mastery_counts: Record<string, { conquered: number; total: number }>;
}

export interface CourseFileOut {
  id: number;
  course_id: number;
  relative_path: string;
  file_type: string;
  sha256: string;
  page_count: number;
  size_bytes: number;
  ingested_at: string;
}

export interface CourseSummary {
  id: number;
  slug: string;
  code: string;
  title: string;
  description: string;
  source_folder: string;
  notation_sheet: string;
  file_count: number;
  exercise_count: number;
  topic_count: number;
  avg_retrievability: number;
}

export interface CourseDetail extends CourseSummary {
  topics: TopicSummary[];
  files: CourseFileOut[];
}

export interface ExerciseOut {
  id: number;
  course_id: number;
  topic_id: number | null;
  topic_slug: string | null;
  topic_title: string | null;
  source_type: string;
  source_file_id: number | null;
  source_page: number | null;
  title: string;
  crop_image_url: string | null;
  has_figure: boolean;
  problem_markdown: string;
  ocr_status: string;
  chapter_notation: string;
  difficulty_tier: "5m" | "10m" | "20+m";
  difficulty_score: number;
  difficulty_elo: number;
  difficulty_calibrated: boolean;
  exam_points: number | null;
  subpart_count: number;
  has_deterministic_grader: boolean;
  reference_status: string;
  reference_sympy_verified: boolean;
  conquered: boolean;
  best_score: number;
  attempt_count: number;
  created_at: string;
}

export interface ReferenceSolutionOut {
  id: number;
  exercise_id: number;
  status: string;
  model_used: string;
  thinking_level: string;
  escalated: boolean;
  escalation_reason: string | null;
  solution_markdown: string;
  final_answer: string;
  acceptable_equivalents: string[];
  rubric: Array<{ id?: string; description?: string; weight?: number; key_expression?: string }>;
  sympy_code: string;
  sympy_verified: boolean;
  sympy_stdout: string;
  sympy_error: string;
  concepts_tested: string[];
  total_cost_usd: number;
  completed_at: string | null;
}

export interface PipelineStep {
  step: string;
  status: string;
  model?: string;
  thinking_level?: string;
  cost_usd?: number;
  input_tokens?: number;
  cached_input_tokens?: number;
  output_tokens?: number;
  verdict?: string;
  score?: number;
  method?: string;
  reason?: string;
  sympy_verified?: boolean;
  escalated?: boolean;
  stdout?: string;
  error?: string;
}

export interface AttemptOut {
  id: number;
  exercise_id: number;
  course_id: number;
  topic_id: number | null;
  submission_mode: string;
  user_answer_text: string;
  uploaded_image_url: string | null;
  transcription_markdown: string | null;
  transcription_confirmed: boolean;
  transcription_meta: Record<string, unknown>;
  active_seconds: number;
  status: string;
  verdict: string | null;
  score: number;
  is_correct: boolean;
  rubric_breakdown: Array<{ milestone_id?: string; awarded?: number; max_weight?: number; note?: string }>;
  error_location: string | null;
  feedback_markdown: string;
  socratic_hint: string | null;
  weak_concepts: string[];
  grader_model: string;
  agent2_completed_at: string | null;
  agent1_started_at: string | null;
  agent1_completed_at: string | null;
  pipeline_trace: PipelineStep[];
  total_cost_usd: number;
  created_at: string;
  reference_solution: ReferenceSolutionOut | null;
}

export interface ConqueredDetailOut {
  exercise: ExerciseOut;
  attempt: AttemptOut;
  reference_solution: ReferenceSolutionOut | null;
}

export interface UsageSummaryOut {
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
  scorer_model: string;
  scorer_fallback_model: string;
  scorer_tier: string;
  fast_reasoner_model: string;
  frontier_reasoner_model: string;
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
  topic_id: number | null;
  role: "user" | "assistant";
  content_markdown: string;
  citations: Array<{ source_file: string; page: number; excerpt: string }>;
  flagged_weak: string[];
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
      // ignore json parse error
    }
    throw new Error(detail);
  }
  return res.json() as Promise<T>;
}
