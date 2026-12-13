package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (s *Server) handleGetPDFSlice(w http.ResponseWriter, r *http.Request) {
	docID, err := strconv.Atoi(r.PathValue("doc_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid doc_id")
		return
	}
	start := queryInt(r, "start", 1, 1, 10000)
	end := queryInt(r, "end", 10, 1, 10000)

	var relPath, absPath, fType string
	if err := s.readConn().QueryRow("SELECT relative_path, abs_path, file_type FROM course_documents WHERE id = ?", docID).
		Scan(&relPath, &absPath, &fType); err != nil {
		writeError(w, http.StatusNotFound, "Document not found")
		return
	}
	if fType != "pdf" {
		writeError(w, http.StatusBadRequest, "Only PDF documents support page slicing")
		return
	}
	pdfBytes, err := s.PDFHelper.SlicePDFPages(absPath, start, end)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	stem := strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	fname := fmt.Sprintf("%s_p%d-%d.pdf", stem, start, end)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, fname))
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handleGetPDFPagePNG(w http.ResponseWriter, r *http.Request) {
	docID, err := strconv.Atoi(r.PathValue("doc_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid doc_id")
		return
	}
	pageNum, err := strconv.Atoi(r.PathValue("page_number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid page_number")
		return
	}
	dpi := queryInt(r, "dpi", 150, 72, 220)

	var absPath, fType string
	if err := s.readConn().QueryRow("SELECT abs_path, file_type FROM course_documents WHERE id = ?", docID).
		Scan(&absPath, &fType); err != nil || fType != "pdf" {
		writeError(w, http.StatusNotFound, "PDF document not found")
		return
	}
	if _, err := os.Stat(absPath); err != nil {
		writeError(w, http.StatusNotFound, "PDF file missing on disk")
		return
	}
	pngBytes, err := s.PDFHelper.RenderPagePNG(absPath, pageNum, dpi)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}

func (s *Server) handleStreamMedia(w http.ResponseWriter, r *http.Request) {
	docID, err := strconv.Atoi(r.PathValue("doc_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid doc_id")
		return
	}
	var absPath string
	if err := s.readConn().QueryRow("SELECT abs_path FROM course_documents WHERE id = ?", docID).Scan(&absPath); err != nil {
		writeError(w, http.StatusNotFound, "Media document not found")
		return
	}
	if _, err := os.Stat(absPath); err != nil {
		writeError(w, http.StatusNotFound, "Media file missing on disk")
		return
	}
	http.ServeFile(w, r, absPath)
}
