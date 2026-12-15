package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"kognity-backend/internal/typstengine"
)

type typstPayload struct {
	Source string `json:"source"`
	Theme  string `json:"theme,omitempty"`
}

type exercisePDF struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Page int    `json:"page"`
}

func (s *Server) typstRenderer() *typstengine.Renderer {
	if s.Typst == nil {
		s.Typst = typstengine.NewRenderer()
	}
	return s.Typst
}

func (s *Server) handleProblemTypst(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, 400, "Invalid problem")
		return
	}
	if r.Method == "PUT" {
		var exists int
		if s.readConn().QueryRow("SELECT 1 FROM problems WHERE id=?", id).Scan(&exists) != nil {
			writeError(w, 404, "Problem not found")
			return
		}
		var p typstPayload
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&p) != nil {
			writeError(w, 400, "Invalid source")
			return
		}
		if _, err = s.DB.Exec("INSERT INTO problem_typst (problem_id, source) VALUES (?, ?) ON CONFLICT(problem_id) DO UPDATE SET source=excluded.source", id, p.Source); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, typstPayload{Source: p.Source})
		return
	}
	var source, raw, markdown string
	var pdf exercisePDF
	err = s.readConn().QueryRow(`SELECT coalesce(t.source,''),p.raw_extracted_text,p.problem_markdown,
		coalesce(d.id,0),coalesce(d.relative_path,''),coalesce(p.source_page,0)
		FROM problems p LEFT JOIN problem_typst t ON t.problem_id=p.id
		LEFT JOIN course_documents d ON d.id=p.source_doc_id AND d.file_type='pdf' WHERE p.id=?`, id).
		Scan(&source, &raw, &markdown, &pdf.ID, &pdf.Name, &pdf.Page)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "Problem not found")
		return
	}
	if err != nil {
		writeError(w, 500, "Could not load the exercise statement")
		return
	}
	// Older imports wrapped their extracted text in a Typst raw block.
	if text, open := strings.CutPrefix(source, "```\n"); open {
		if text, closed := strings.CutSuffix(text, "\n```"); closed &&
			(text == strings.ReplaceAll(strings.TrimSpace(raw), "`", "'") || text == strings.ReplaceAll(strings.TrimSpace(markdown), "`", "'")) {
			source = ""
		}
	}
	result := struct {
		Source string       `json:"source"`
		PDF    *exercisePDF `json:"pdf,omitempty"`
	}{Source: source}
	if pdf.ID > 0 {
		pdf.Name = filepath.Base(pdf.Name)
		result.PDF = &pdf
	}
	writeJSON(w, 200, result)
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
	writeJSON(w, 200, typstPayload{Source: source})
}

func (s *Server) handleRenderTypst(w http.ResponseWriter, r *http.Request) {
	var p typstPayload
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&p) != nil || strings.TrimSpace(p.Source) == "" {
		writeError(w, 400, "Typst source is required")
		return
	}
	svg, err := s.typstRenderer().RenderSVG(r.Context(), p.Source, p.Theme)
	if err != nil {
		switch {
		case errors.Is(err, typstengine.ErrUnsafeSource):
			writeError(w, 400, err.Error())
		case errors.Is(err, typstengine.ErrCompilerNotFound):
			writeError(w, 503, err.Error())
		default:
			writeError(w, 400, err.Error())
		}
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(svg)
}
