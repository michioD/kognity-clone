package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Settings struct {
	RootDir                   string
	CourseDir                 string
	DataDir                   string
	SkillsDir                 string
	DatabaseURL               string
	GeminiAPIKey              string
	OllamaBaseURL             string
	OCRProvider               string
	OCRModel                  string
	OpenAICompatBaseURL       string
	OpenAICompatAPIKey        string
	SolutionModel             string
	SolutionThinkingLevel     string
	EscalateOnSympyFail       bool
	SocraticHintModel         string
	SocraticHintThinkingLevel string
	GraderStandardModel       string
	GraderHardModel           string
	TranscriberModel          string
	ScorerModel               string
	ScorerFallbackModel       string
	ScorerTier                string
	MaxOutputTokens           int
	AutoSyncOnStartup         bool
	Port                      string
}

func findRootDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	// Walk up to locate repo root (containing skills/ or course-dir/ or backend/)
	cur := wd
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(cur, "skills")); err == nil {
			return cur
		}
		if filepath.Base(cur) == "backend" {
			parent := filepath.Dir(cur)
			return parent
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if filepath.Base(wd) == "backend" {
		return filepath.Dir(wd)
	}
	return wd
}

func loadDotEnv(envPath string) {
	f, err := os.Open(envPath)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:eq])
		v := strings.TrimSpace(line[eq+1:])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func envBool(k string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	if v == "" {
		return fallback
	}
	return v == "true" || v == "1" || v == "yes"
}

func envInt(k string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func Load() *Settings {
	root := findRootDir()
	loadDotEnv(filepath.Join(root, ".env"))

	return &Settings{
		RootDir:                   root,
		CourseDir:                 envOr("COURSE_DIR", filepath.Join(root, "course-dir")),
		DataDir:                   envOr("DATA_DIR", filepath.Join(root, "data")),
		SkillsDir:                 envOr("SKILLS_DIR", filepath.Join(root, "skills")),
		DatabaseURL:               envOr("DATABASE_URL", ""),
		GeminiAPIKey:              envOr("GEMINI_API_KEY", ""),
		OllamaBaseURL:             envOr("OLLAMA_BASE_URL", "http://localhost:11434"),
		OCRProvider:               envOr("OCR_PROVIDER", "ollama"),
		OCRModel:                  envOr("OCR_MODEL", "glm-ocr"),
		OpenAICompatBaseURL:       envOr("OPENAI_COMPAT_BASE_URL", ""),
		OpenAICompatAPIKey:        envOr("OPENAI_COMPAT_API_KEY", ""),
		SolutionModel:             envOr("SOLUTION_MODEL", "gemini-4-neon"),
		SolutionThinkingLevel:     envOr("SOLUTION_THINKING_LEVEL", "medium"),
		EscalateOnSympyFail:       envBool("ESCALATE_ON_SYMPY_FAIL", true),
		SocraticHintModel:         envOr("SOCRATIC_HINT_MODEL", "gemini-4-hydrogen"),
		SocraticHintThinkingLevel: envOr("SOCRATIC_HINT_THINKING_LEVEL", "high"),
		GraderStandardModel:       envOr("GRADER_STANDARD_MODEL", "gemini-4-hydrogen"),
		GraderHardModel:           envOr("GRADER_HARD_MODEL", "gemini-4-neon"),
		TranscriberModel:          envOr("TRANSCRIBER_MODEL", "gemini-4-hydrogen"),
		ScorerModel:               envOr("SCORER_MODEL", "gemini-3.8-flash"),
		ScorerFallbackModel:       envOr("SCORER_FALLBACK_MODEL", "gemini-4-hydrogen"),
		ScorerTier:                envOr("SCORER_TIER", "flex"),
		MaxOutputTokens:           envInt("MAX_OUTPUT_TOKENS", 16384),
		AutoSyncOnStartup:         envBool("AUTO_SYNC_ON_STARTUP", false),
		Port:                      envOr("PORT", envOr("BACKEND_PORT", "8000")),
	}
}

func (s *Settings) resolvePath(raw string) string {
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Clean(filepath.Join(s.RootDir, raw))
}

func (s *Settings) ResolvedDataDir() string    { return s.resolvePath(s.DataDir) }
func (s *Settings) ResolvedUploadsDir() string { return filepath.Join(s.ResolvedDataDir(), "uploads") }
func (s *Settings) ResolvedCropsDir() string   { return filepath.Join(s.ResolvedUploadsDir(), "crops") }
func (s *Settings) ResolvedSubmissionsDir() string {
	return filepath.Join(s.ResolvedUploadsDir(), "submissions")
}
func (s *Settings) ResolvedSlicesDir() string { return filepath.Join(s.ResolvedUploadsDir(), "slices") }
func (s *Settings) ResolvedMediaDir() string  { return filepath.Join(s.ResolvedUploadsDir(), "media") }
func (s *Settings) ResolvedCourseDir() string { return s.resolvePath(s.CourseDir) }
func (s *Settings) ResolvedSkillsDir() string { return s.resolvePath(s.SkillsDir) }

func (s *Settings) ResolvedDBPath() string {
	if s.DatabaseURL != "" {
		raw := s.DatabaseURL
		for _, prefix := range []string{"sqlite+aiosqlite:///", "sqlite:///", "file:"} {
			if strings.HasPrefix(raw, prefix) {
				rel := strings.TrimPrefix(raw, prefix)
				if idx := strings.IndexByte(rel, '?'); idx >= 0 {
					rel = rel[:idx]
				}
				return s.resolvePath(rel)
			}
		}
	}
	return filepath.Join(s.ResolvedDataDir(), "app.db")
}

func (s *Settings) WorkersDir() string {
	cand := filepath.Join(s.RootDir, "backend", "workers")
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	cand2 := filepath.Join(s.RootDir, "workers")
	if _, err := os.Stat(cand2); err == nil {
		return cand2
	}
	return cand
}

func (s *Settings) PythonExecutable() string {
	if p := os.Getenv("PYTHON_BIN"); p != "" {
		return p
	}
	venvPy := filepath.Join(s.RootDir, "backend", ".venv", "bin", "python")
	if _, err := os.Stat(venvPy); err == nil {
		return venvPy
	}
	if _, err := os.Stat("/opt/venv/bin/python"); err == nil {
		return "/opt/venv/bin/python"
	}
	return "python3"
}

func (s *Settings) EnsureDirs() error {
	dirs := []string{
		s.ResolvedDataDir(),
		s.ResolvedUploadsDir(),
		s.ResolvedCropsDir(),
		s.ResolvedSubmissionsDir(),
		s.ResolvedSlicesDir(),
		s.ResolvedMediaDir(),
		s.ResolvedSkillsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}
