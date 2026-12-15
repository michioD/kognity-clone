package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func timeNonce() int64 { return time.Now().UnixNano() }

func (s *Server) handleCreateTopic(w http.ResponseWriter, r *http.Request) {
	courseID, _, _, _, _, _, _, ok := s.resolveCourseRow(r.PathValue("course_id_or_slug"))
	if !ok {
		writeError(w, http.StatusNotFound, "Course not found")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "Title is required")
		return
	}
	title := strings.TrimSpace(req.Title)
	res, err := s.DB.Exec(`INSERT INTO topics (course_id, slug, title, order_index) VALUES (?, ?, ?, (SELECT COALESCE(MAX(order_index), -1)+1 FROM topics WHERE course_id = ?))`, courseID, fmt.Sprintf("%s-%d", slugify(title), timeNonce()), title, courseID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "title": title})
}

func (s *Server) handleCreateSubtopic(w http.ResponseWriter, r *http.Request) {
	topicID, err := strconv.Atoi(r.PathValue("topic_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid topic")
		return
	}
	var courseID int
	if s.DB.QueryRow("SELECT course_id FROM topics WHERE id = ?", topicID).Scan(&courseID) != nil {
		writeError(w, http.StatusNotFound, "Topic not found")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "Title is required")
		return
	}
	title := strings.TrimSpace(req.Title)
	res, err := s.DB.Exec(`INSERT INTO subtopics (course_id, topic_id, slug, title, order_index) VALUES (?, ?, ?, ?, (SELECT COALESCE(MAX(order_index), -1)+1 FROM subtopics WHERE topic_id = ?))`, courseID, topicID, fmt.Sprintf("%s-%d", slugify(title), timeNonce()), title, topicID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "title": title})
}
