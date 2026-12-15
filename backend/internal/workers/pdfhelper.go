package workers

import (
	"archive/zip"
	"bytes"
	"container/list"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

type TOCEntry struct {
	Level     int    `json:"level"`
	Title     string `json:"title"`
	StartPage int    `json:"start_page"`
	EndPage   int    `json:"end_page"`
}

type PDFPageText struct {
	Page int    `json:"page"`
	Text string `json:"text"`
}

type ExtractedCrop struct {
	Title       string `json:"title"`
	PageNumber  int    `json:"page_number"`
	CropRelPath string `json:"crop_rel_path"`
	HasFigure   bool   `json:"has_figure"`
	RawText     string `json:"raw_text"`
	SourceHash  string `json:"source_hash"`
}

type MediaSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

type sliceCacheItem struct {
	key  string
	data []byte
}

type PDFHelper struct {
	pythonBin  string
	scriptPath string
	session    *pdfProcess

	cacheMu sync.Mutex
	cache   map[string]*list.Element
	lru     *list.List
	maxCap  int
}

func NewPDFHelper(pythonBin, workersDir string) *PDFHelper {
	return &PDFHelper{
		pythonBin:  pythonBin,
		scriptPath: filepath.Join(workersDir, "pdf_worker.py"),
		cache:      make(map[string]*list.Element),
		lru:        list.New(),
		maxCap:     64,
	}
}

// Session creates a lazy, single-consumer worker for a sequence of PDF operations.
// The caller owns the session and closes it when the folder finishes.
func (h *PDFHelper) Session() *PDFHelper {
	return &PDFHelper{pythonBin: h.pythonBin, scriptPath: h.scriptPath, session: &pdfProcess{}}
}

type pdfProcess struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *json.Decoder
}

func (h *PDFHelper) Close() {
	p := h.session
	if p != nil && p.cmd != nil {
		p.input.Close()
		p.cmd.Wait()
		*p = pdfProcess{}
	}
}

func (h *PDFHelper) request(req map[string]any) ([]byte, error) {
	p := h.session
	if p.cmd == nil {
		cmd := exec.Command(h.pythonBin, h.scriptPath, "--stream")
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return nil, err
		}
		if err = cmd.Start(); err != nil {
			in.Close()
			out.Close()
			return nil, err
		}
		p.cmd, p.input, p.output = cmd, in, json.NewDecoder(out)
	}
	var raw json.RawMessage
	err := json.NewEncoder(p.input).Encode(req)
	if err == nil {
		err = p.output.Decode(&raw)
	}
	if err != nil {
		p.cmd.Process.Kill()
		h.Close()
	}
	return raw, err
}

func (h *PDFHelper) runPythonOp(req map[string]any) ([]byte, error) {
	if _, err := os.Stat(h.scriptPath); err != nil {
		return nil, err
	}
	if h.session != nil && req["op"] != "transcribe_media" {
		return h.request(req)
	}
	payload, _ := json.Marshal(req)
	cmd := exec.Command(h.pythonBin, h.scriptPath)
	cmd.Stdin = bytes.NewReader(payload)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("pdf_worker failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), nil
}

// SlicePDFPages slices [startPage..endPage] (1-indexed inclusive) into a standalone PDF byte stream in pure Go via pdfcpu, with LRU caching.
func (h *PDFHelper) SlicePDFPages(pdfPath string, startPage, endPage int) ([]byte, error) {
	info, err := os.Stat(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("PDF not found: %w", err)
	}
	absPath, _ := filepath.Abs(pdfPath)
	cacheKey := fmt.Sprintf("%s:%d:%d:%d", absPath, info.ModTime().UnixNano(), startPage, endPage)

	h.cacheMu.Lock()
	if el, ok := h.cache[cacheKey]; ok {
		h.lru.MoveToFront(el)
		data := el.Value.(*sliceCacheItem).data
		h.cacheMu.Unlock()
		return data, nil
	}
	h.cacheMu.Unlock()

	total, err := api.PageCountFile(context.Background(), absPath)
	if err != nil || total <= 0 {
		return nil, fmt.Errorf("failed to inspect PDF page count: %v", err)
	}
	if startPage < 1 {
		startPage = 1
	}
	if startPage > total {
		startPage = total
	}
	if endPage < startPage {
		endPage = startPage
	}
	if endPage > total {
		endPage = total
	}

	pageSel := []string{fmt.Sprintf("%d-%d", startPage, endPage)}
	var outBuf bytes.Buffer
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if err := api.Trim(context.Background(), f, &outBuf, pageSel, nil); err != nil {
		return nil, fmt.Errorf("pdfcpu trim failed: %w", err)
	}
	pdfBytes := outBuf.Bytes()

	h.cacheMu.Lock()
	if _, exists := h.cache[cacheKey]; !exists {
		if h.lru.Len() >= h.maxCap {
			oldest := h.lru.Back()
			if oldest != nil {
				item := h.lru.Remove(oldest).(*sliceCacheItem)
				delete(h.cache, item.key)
			}
		}
		el := h.lru.PushFront(&sliceCacheItem{key: cacheKey, data: pdfBytes})
		h.cache[cacheKey] = el
	}
	h.cacheMu.Unlock()

	return pdfBytes, nil
}

func (h *PDFHelper) ExtractPDF(pdfPath string) ([]PDFPageText, int, []TOCEntry) {
	raw, err := h.runPythonOp(map[string]any{
		"op":       "extract_pdf",
		"pdf_path": pdfPath,
	})
	if err == nil {
		var resp struct {
			Ok        bool          `json:"ok"`
			PageCount int           `json:"page_count"`
			TOC       []TOCEntry    `json:"toc"`
			Pages     []PDFPageText `json:"pages"`
		}
		if json.Unmarshal(raw, &resp) == nil && resp.Ok {
			return resp.Pages, resp.PageCount, resp.TOC
		}
	}
	// Pure-Go fallback page count when pymupdf is unavailable
	cnt, err := api.PageCountFile(context.Background(), pdfPath)
	if err != nil {
		cnt = 1
	}
	return nil, cnt, nil
}

func (h *PDFHelper) RenderPagePNG(pdfPath string, pageNumber, dpi int) ([]byte, error) {
	raw, err := h.runPythonOp(map[string]any{
		"op":          "render_page",
		"pdf_path":    pdfPath,
		"page_number": pageNumber,
		"dpi":         dpi,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Ok     bool   `json:"ok"`
		PNGB64 string `json:"png_b64"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if !resp.Ok {
		return nil, fmt.Errorf("%s", resp.Error)
	}
	return base64.StdEncoding.DecodeString(resp.PNGB64)
}

func (h *PDFHelper) CropExercisesAuto(pdfPath, courseSlug, relPDFPath, cropsDir string, maxCrops int) []ExtractedCrop {
	crops, _ := h.ExtractCrops(pdfPath, courseSlug, relPDFPath, cropsDir, maxCrops, false)
	return crops
}

func (h *PDFHelper) ExtractCrops(pdfPath, courseSlug, relPDFPath, cropsDir string, maxCrops int, textbook bool) ([]ExtractedCrop, error) {
	raw, err := h.runPythonOp(map[string]any{
		"op":           "crop_auto",
		"pdf_path":     pdfPath,
		"course_slug":  courseSlug,
		"rel_pdf_path": relPDFPath,
		"crops_dir":    cropsDir,
		"max_crops":    maxCrops,
		"textbook":     textbook,
		"dpi":          150,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Ok    bool `json:"ok"`
		Error string
		Crops []ExtractedCrop `json:"crops"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if !resp.Ok {
		return nil, fmt.Errorf("crop extraction failed: %s", resp.Error)
	}
	return resp.Crops, nil
}

func (h *PDFHelper) CropManualRegion(pdfPath, courseSlug, relPDFPath, cropsDir string, pageNumber int, x0, y0, x1, y1 float64, title string) (*ExtractedCrop, error) {
	return h.cropRegion(pdfPath, courseSlug, relPDFPath, cropsDir, pageNumber, x0, y0, x1, y1, title, "", false)
}

func (h *PDFHelper) CropExerciseRegion(pdfPath, courseSlug, relPDFPath, cropsDir string, pageNumber int, x0, y0, x1, y1 float64, title, exerciseText string) (*ExtractedCrop, error) {
	return h.cropRegion(pdfPath, courseSlug, relPDFPath, cropsDir, pageNumber, x0, y0, x1, y1, title, exerciseText, true)
}

func (h *PDFHelper) cropRegion(pdfPath, courseSlug, relPDFPath, cropsDir string, pageNumber int, x0, y0, x1, y1 float64, title, exerciseText string, smartExpand bool) (*ExtractedCrop, error) {
	raw, err := h.runPythonOp(map[string]any{
		"op":            "crop_manual",
		"pdf_path":      pdfPath,
		"course_slug":   courseSlug,
		"rel_pdf_path":  relPDFPath,
		"crops_dir":     cropsDir,
		"page_number":   pageNumber,
		"x0":            x0,
		"y0":            y0,
		"x1":            x1,
		"y1":            y1,
		"title":         title,
		"exercise_text": exerciseText,
		"smart_expand":  smartExpand,
		"dpi":           150,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Ok    bool           `json:"ok"`
		Crop  *ExtractedCrop `json:"crop"`
		Error string         `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if !resp.Ok || resp.Crop == nil {
		return nil, fmt.Errorf("%s", resp.Error)
	}
	return resp.Crop, nil
}

func (h *PDFHelper) TranscribeMedia(absPath string) []MediaSegment {
	raw, err := h.runPythonOp(map[string]any{
		"op":       "transcribe_media",
		"abs_path": absPath,
	})
	if err == nil {
		var resp struct {
			Ok       bool           `json:"ok"`
			Segments []MediaSegment `json:"segments"`
		}
		if json.Unmarshal(raw, &resp) == nil && resp.Ok && len(resp.Segments) > 0 {
			return resp.Segments
		}
	}
	return []MediaSegment{{
		Start: 0.0,
		End:   10.0,
		Text:  fmt.Sprintf("Media file %s indexed.", filepath.Base(absPath)),
	}}
}

// Pure-Go DOCX/PPTX/ZIP helpers (zero external dependencies)

func extractXMLTextTokens(xmlBytes []byte, tagLocal string) string {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var parts []string
	var cur strings.Builder
	inside := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == tagLocal {
				inside = true
				cur.Reset()
			}
		case xml.CharData:
			if inside {
				cur.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == tagLocal && inside {
				s := strings.TrimSpace(cur.String())
				if s != "" {
					parts = append(parts, s)
				}
				inside = false
			}
		}
	}
	return strings.Join(parts, " ")
}

func ExtractDocxText(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			b, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return "", err
			}
			return extractXMLTextTokens(b, "t"), nil
		}
	}
	return "", nil
}

func ExtractPptxSlides(path string) ([]PDFPageText, int, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, 0, err
	}
	defer zr.Close()
	type slideEntry struct {
		num  int
		file *zip.File
	}
	var slides []slideEntry
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(f.Name, "ppt/slides/slide"), ".xml")
			n, err := strconv.Atoi(numStr)
			if err == nil {
				slides = append(slides, slideEntry{num: n, file: f})
			}
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })
	var out []PDFPageText
	for _, s := range slides {
		rc, err := s.file.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			continue
		}
		txt := extractXMLTextTokens(b, "t")
		if txt != "" {
			out = append(out, PDFPageText{Page: s.num, Text: txt})
		}
	}
	return out, len(slides), nil
}

func ExtractZipSafe(zipPath, destDir string) ([]string, error) {
	destRoot, err := filepath.Abs(destDir)
	if err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	var extracted []string
	for _, member := range zr.File {
		if member.FileInfo().IsDir() {
			continue
		}
		if strings.Contains(member.Name, "__MACOSX") {
			continue
		}
		cleanRel := filepath.Clean(member.Name)
		if filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			continue
		}
		skipHidden := false
		for _, part := range strings.Split(filepath.ToSlash(cleanRel), "/") {
			if strings.HasPrefix(part, ".") {
				skipHidden = true
				break
			}
		}
		if skipHidden {
			continue
		}
		target := filepath.Join(destRoot, cleanRel)
		if !strings.HasPrefix(target, destRoot+string(os.PathSeparator)) && target != destRoot {
			continue // Zip Slip guard
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		rc, err := member.Open()
		if err != nil {
			return nil, err
		}
		outFile, err := os.Create(target)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		_, copyErr := io.Copy(outFile, rc)
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		extracted = append(extracted, target)
	}
	return extracted, nil
}
