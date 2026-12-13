package api

import (
	"database/sql"
	"net/http"
	"strconv"

	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/llm"
)

func (s *Server) handleResync(w http.ResponseWriter, _ *http.Request) {
	stats, err := coursesync.SyncCoursesFromDir(s.DB, s.Cfg, s.PDFHelper, "", true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleOCRHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, llm.CheckLocalOCRHealth(s.DB, s.Cfg))
}

func (s *Server) handleListTopics(w http.ResponseWriter, r *http.Request) {
	cidRaw := r.URL.Query().Get("course_id")
	var rows *sql.Rows
	var err error
	if cidRaw != "" {
		cid, cerr := strconv.Atoi(cidRaw)
		if cerr != nil {
			writeError(w, http.StatusBadRequest, "Invalid course_id")
			return
		}
		rows, err = s.readConn().Query(`
			SELECT t.id, t.course_id, t.slug, t.title, t.description, t.order_index,
			       COALESCE(mr.mastery_pct, 0.0), COALESCE(mr.active_seconds, 0)
			FROM topics t
			LEFT JOIN mastery_rollups mr ON mr.entity_type='topic' AND mr.entity_id=t.id
			WHERE t.course_id = ?
			ORDER BY t.order_index ASC
		`, cid)
	} else {
		rows, err = s.readConn().Query(`
			SELECT t.id, t.course_id, t.slug, t.title, t.description, t.order_index,
			       COALESCE(mr.mastery_pct, 0.0), COALESCE(mr.active_seconds, 0)
			FROM topics t
			LEFT JOIN mastery_rollups mr ON mr.entity_type='topic' AND mr.entity_id=t.id
			ORDER BY t.course_id ASC, t.order_index ASC
		`)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cid, ord, act int
		var sl, tit, desc string
		var mp float64
		if rows.Scan(&id, &cid, &sl, &tit, &desc, &ord, &mp, &act) == nil {
			out = append(out, map[string]any{
				"id": id, "course_id": cid, "slug": sl, "title": tit,
				"description": desc, "order_index": ord, "mastery_pct": mp, "active_seconds": act,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListSubtopicKCs(w http.ResponseWriter, r *http.Request) {
	sid, err := strconv.Atoi(r.PathValue("subtopic_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid subtopic_id")
		return
	}
	rows, err := s.readConn().Query(`
		SELECT DISTINCT kc.id, kc.course_id, kc.slug, kc.name, kc.description, kc.notation, kc.mastery_score
		FROM knowledge_components kc
		JOIN problem_kcs pk ON pk.kc_id = kc.id
		JOIN problems p ON p.id = pk.problem_id
		WHERE p.subtopic_id = ?
	`, sid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cid int
		var sl, nm, desc, not string
		var ms float64
		if rows.Scan(&id, &cid, &sl, &nm, &desc, &not, &ms) == nil {
			out = append(out, map[string]any{
				"id": id, "course_id": cid, "slug": sl, "name": nm,
				"description": desc, "notation": not, "mastery_score": ms,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
