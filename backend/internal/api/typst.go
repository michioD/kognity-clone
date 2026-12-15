package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type typstPayload struct {
	Source string `json:"source"`
}

func (s *Server) handleProblemTypst(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, 400, "Invalid problem")
		return
	}
	var exists int
	if s.readConn().QueryRow("SELECT 1 FROM problems WHERE id=?", id).Scan(&exists) != nil {
		writeError(w, 404, "Problem not found")
		return
	}
	if r.Method == "PUT" {
		var p typstPayload
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&p) != nil {
			writeError(w, 400, "Invalid source")
			return
		}
		if _, err = s.DB.Exec("INSERT INTO problem_typst (problem_id, source) VALUES (?, ?) ON CONFLICT(problem_id) DO UPDATE SET source=excluded.source", id, p.Source); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, p)
		return
	}
	var source string
	_ = s.readConn().QueryRow("SELECT source FROM problem_typst WHERE problem_id=?", id).Scan(&source)
	writeJSON(w, 200, typstPayload{source})
}
func (s *Server) handleReferenceTypst(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("subtopic_id"))
	if err != nil {
		writeError(w, 400, "Invalid subtopic")
		return
	}
	var source string
	if s.readConn().QueryRow("SELECT formula_notes FROM subtopics WHERE id=?", id).Scan(&source) != nil {
		writeError(w, 404, "Subtopic not found")
		return
	}
	if r.Method == "PUT" {
		var p typstPayload
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&p) != nil {
			writeError(w, 400, "Invalid source")
			return
		}
		if _, err = s.DB.Exec("UPDATE subtopics SET formula_notes=? WHERE id=?", p.Source, id); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		source = p.Source
	}
	writeJSON(w, 200, typstPayload{source})
}
func (s *Server) handleRenderTypst(w http.ResponseWriter, r *http.Request) {
	var p typstPayload
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&p) != nil || strings.TrimSpace(p.Source) == "" {
		writeError(w, 400, "Typst source is required")
		return
	}
	// Restrict imports and file access for user supplied source. Rendering uses an empty root.
	lowered := strings.ToLower(p.Source)
	for _, word := range []string{"#import", "#include", "#read", "#eval", "@preview", "@local"} {
		if strings.Contains(lowered, word) {
			writeError(w, 400, "Imports and file access are unavailable in reference sheets")
			return
		}
	}
	dir, err := os.MkdirTemp("", "kognity-typst-*")
	if err != nil {
		writeError(w, 500, "Cannot prepare renderer")
		return
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "input.typ")
	output := filepath.Join(dir, "output.svg")
	if os.WriteFile(input, []byte("#set page(width: 720pt, height: auto, margin: 20pt)\n"+p.Source), 0600) != nil {
		writeError(w, 500, "Cannot prepare source")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "typst", "compile", "--root", dir, "--format", "svg", input, output)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CACHE_HOME=" + dir}
	if out, err := cmd.CombinedOutput(); err != nil {
		if _, ok := err.(*exec.Error); ok {
			writeError(w, 503, "Typst compiler is not installed")
			return
		}
		writeError(w, 400, "Typst could not render this source: "+string(out))
		return
	}
	svg, err := os.ReadFile(output)
	if err != nil {
		writeError(w, 500, "Cannot read rendered output")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	_, _ = w.Write(svg)
}
