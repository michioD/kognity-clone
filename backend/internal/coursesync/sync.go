package coursesync

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/difficulty"
	"kognity-backend/internal/drills"
	"kognity-backend/internal/mastery"
	"kognity-backend/internal/workers"
)

var SupportedExtensions = map[string]bool{
	".pdf":  true,
	".docx": true,
	".pptx": true,
	".md":   true,
	".txt":  true,
}

type kcSpec struct {
	Slug, Name string
	Prereqs    []string
}
type subtopicSpec struct {
	Slug, Title, FormulaNotes string
}
type topicSpec struct {
	Slug, Title, Description string
	Subtopics                []subtopicSpec
}
type courseSpec struct {
	Slug, Code, Title, Description, NotationSheet string
	FolderPatterns                                []string
	KCs                                           []kcSpec
	Topics                                        []topicSpec
}

var PreinjectedCourses = []courseSpec{
	{
		Slug:           "el2805",
		Code:           "EL2805",
		Title:          "Reinforcement Learning",
		Description:    "Markov processes, MDPs, dynamic programming, multi-armed bandits, TD/Q-learning/SARSA, function approximation, and policy gradients.",
		FolderPatterns: []string{"el2805", "reinforcement-learning"},
		NotationSheet:  "EL2805 Reinforcement Learning: s in S, a in A, gamma in [0,1), P(s'|s,a), pi(a|s), G_t = sum gamma^k R_{t+k+1}, V^pi(s), Q^pi(s,a), T*V(s)=max_a[r+gamma sum P(s'|s,a)V(s')].",
		KCs: []kcSpec{
			{Slug: "discounted-return", Name: "Discounted Return G_t"},
			{Slug: "bellman-optimality", Name: "Bellman Optimality Backup", Prereqs: []string{"discounted-return"}},
			{Slug: "td-bootstrapping", Name: "TD / Q-Learning Bootstrapping", Prereqs: []string{"bellman-optimality"}},
		},
		Topics: []topicSpec{
			{
				Slug: "mdps-and-dp", Title: "Topic 1: MDPs & Dynamic Programming",
				Description: "Returns, value functions, and Bellman expectation/optimality backups.",
				Subtopics: []subtopicSpec{
					{Slug: "mdp-returns", Title: "1.1 Markov Processes & Returns", FormulaNotes: "$G_t = \\sum_{k=0}^\\infty \\gamma^k R_{t+k+1}$"},
					{Slug: "bellman-dp", Title: "1.2 Bellman Equations & Value Iteration", FormulaNotes: "$V^*(s) = \\max_a [R(s,a) + \\gamma \\sum_{s'} P(s'|s,a)V^*(s')]$"},
				},
			},
			{
				Slug: "model-free-rl", Title: "Topic 2: Model-Free TD & Policy Gradients",
				Description: "Bandits, Q-learning, SARSA, function approximation, and actor-critic.",
				Subtopics: []subtopicSpec{
					{Slug: "td-control", Title: "2.1 Q-Learning & SARSA", FormulaNotes: "$Q(s,a) \\leftarrow Q(s,a) + \\alpha[r + \\gamma \\max_{a'} Q(s',a') - Q(s,a)]$"},
				},
			},
		},
	},
	{
		Slug:           "sf2863",
		Code:           "SF2863",
		Title:          "Systems Engineering",
		Description:    "Discrete/continuous Markov chains, M/M/c queueing models, Jackson networks, inventory optimization, and METRIC spare parts.",
		FolderPatterns: []string{"sf2863", "systems-engineering"},
		NotationSheet:  "SF2863 Systems Engineering: pi P = pi, pi Q = 0, sum pi_i = 1, rho = lambda/(c*mu), a = lambda/mu, L = lambda*W, EOQ Q* = sqrt(2KD/h), Delta EBO_i(s_i)/c_i.",
		KCs: []kcSpec{
			{Slug: "dtmc-balance", Name: "DTMC Balance Equations"},
			{Slug: "mm1-metrics", Name: "M/M/1 Queueing Metrics", Prereqs: []string{"dtmc-balance"}},
			{Slug: "erlang-c", Name: "M/M/c Erlang-C Queueing", Prereqs: []string{"mm1-metrics"}},
			{Slug: "marginal-allocation", Name: "METRIC Marginal Allocation", Prereqs: []string{"mm1-metrics"}},
		},
		Topics: []topicSpec{
			{
				Slug: "markov-and-queues", Title: "Topic 1: Markov Chains & Queueing Models",
				Description: "Balance equations, birth-death queues, M/M/1, and M/M/c Erlang-C.",
				Subtopics: []subtopicSpec{
					{Slug: "dtmc-steady-state", Title: "1.1 Discrete & Continuous Markov Chains", FormulaNotes: "$\\pi P = \\pi,\\; \\sum \\pi_i = 1$"},
					{Slug: "mmc-queueing", Title: "1.2 M/M/1 & M/M/c Queueing", FormulaNotes: "$L = \\frac{\\rho}{1-\\rho},\\; L_q = \\frac{P_0 a^c \\rho}{c!(1-\\rho)^2}$"},
				},
			},
			{
				Slug: "inventory-and-spares", Title: "Topic 2: Inventory & METRIC Spare Parts",
				Description: "EOQ, newsvendor, Palm's theorem, and marginal allocation.",
				Subtopics: []subtopicSpec{
					{Slug: "spare-parts-metric", Title: "2.1 Spare Parts & Marginal Allocation", FormulaNotes: "$i^* = \\arg\\max_i \\frac{\\Delta \\text{EBO}_i(s_i)}{c_i}$"},
				},
			},
		},
	},
	{
		Slug:           "id1200",
		Code:           "ID1200",
		Title:          "ID1200 Operating Systems",
		Description:    "Processes, CPU scheduling, synchronization, deadlocks, virtual memory paging, TLBs, and file systems.",
		FolderPatterns: []string{"id1200", "operating-systems"},
		NotationSheet:  "ID1200 Operating Systems: Turnaround = Completion - Arrival, Waiting = Turnaround - Burst, EAT = alpha*(t_TLB+t_mem) + (1-alpha)*(t_TLB+2*t_mem), Banker's Need = Max - Allocation.",
		KCs: []kcSpec{
			{Slug: "cpu-scheduling-sjf", Name: "CPU Scheduling (SJF / RR)"},
			{Slug: "tlb-paging", Name: "Virtual Memory & TLB Paging", Prereqs: []string{"cpu-scheduling-sjf"}},
			{Slug: "banker-safety", Name: "Deadlock & Banker's Algorithm", Prereqs: []string{"tlb-paging"}},
		},
		Topics: []topicSpec{
			{
				Slug: "processes-scheduling", Title: "Topic 1: Processes, Threads & Scheduling",
				Description: "CPU bursts, SJF, Round-Robin, synchronization, and deadlocks.",
				Subtopics: []subtopicSpec{
					{Slug: "cpu-scheduling", Title: "1.1 CPU Scheduling Policies", FormulaNotes: "$W_{\\text{avg}} = \\frac{1}{n}\\sum (T_{\\text{turnaround}} - T_{\\text{burst}})$"},
					{Slug: "deadlocks-banker", Title: "1.2 Deadlocks & Banker's Safety", FormulaNotes: "$\\text{Need}_i \\le \\text{Work}$"},
				},
			},
			{
				Slug: "memory-and-io", Title: "Topic 2: Virtual Memory & Paging",
				Description: "Page tables, multi-level paging, TLB Effective Access Time, and page replacement.",
				Subtopics: []subtopicSpec{
					{Slug: "virtual-memory-tlb", Title: "2.1 Paging & TLB Performance", FormulaNotes: "$\\text{EAT} = \\alpha(t_{\\text{TLB}}+t_{\\text{mem}}) + (1-\\alpha)(t_{\\text{TLB}}+2t_{\\text{mem}})$"},
				},
			},
		},
	},
	{
		Slug:           "computer-hardware",
		Code:           "COMP-ARCH",
		Title:          "Computer Hardware (ISA to Memory Hierarchy)",
		Description:    "Beginning with Instruction Set Architecture (ISA), advancing through datapaths, pipelining, and cache memory hierarchy.",
		FolderPatterns: []string{"computer-hardware", "hardware", "isa", "comp-arch", "is1200"},
		NotationSheet:  "Computer Hardware (ISA): RV32I 32-bit little-endian RISC-V, R-type funct7[31:25]|rs2[24:20]|rs1[19:15]|funct3[14:12]|rd[11:7]|opcode[6:0], B-type PC-relative signed byte offset, AMAT = HitTime + MissRate * MissPenalty.",
		KCs: []kcSpec{
			{Slug: "rv32i-bitfields", Name: "RV32I Instruction Bit-Fields"},
			{Slug: "pc-relative-branch", Name: "PC-Relative Branch Addressing", Prereqs: []string{"rv32i-bitfields"}},
			{Slug: "cache-amat", Name: "Cache Hierarchy & AMAT", Prereqs: []string{"rv32i-bitfields"}},
		},
		Topics: []topicSpec{
			{
				Slug: "instruction-set-architecture", Title: "Topic 1: Instruction Set Architecture (ISA)",
				Description: "R/I/S/B formats, registers, sign extension, and PC-relative branch offsets.",
				Subtopics: []subtopicSpec{
					{Slug: "isa-encoding", Title: "1.1 RV32I R/I-Type Bit Encoding", FormulaNotes: "`funct7|rs2|rs1|funct3|rd|opcode`"},
					{Slug: "branch-addressing", Title: "1.2 Immediate Sign Extension & Branch Offsets", FormulaNotes: "$\\text{Target} = \\text{PC} + \\text{SignExt}(\\text{imm})$"},
				},
			},
			{
				Slug: "datapath-and-caches", Title: "Topic 2: Pipelining & Memory Hierarchy",
				Description: "Single-cycle datapath, pipeline hazards, and multi-level caches.",
				Subtopics: []subtopicSpec{
					{Slug: "cache-hierarchy", Title: "2.1 Caches & AMAT", FormulaNotes: "$\\text{AMAT} = t_{\\text{hit}} + \\text{MR} \\cdot t_{\\text{miss}}$"},
				},
			},
		},
	},
}

func SHA256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

var repeatedNewlines = regexp.MustCompile(`\n{3,}`)

func chunkText(textContent string, maxChars int) []string {
	clean := strings.TrimSpace(repeatedNewlines.ReplaceAllString(textContent, "\n\n"))
	if clean == "" {
		return nil
	}
	var chunks []string
	start := 0
	for start < len(clean) {
		end := start + maxChars
		if end > len(clean) {
			end = len(clean)
		} else {
			if idx := strings.LastIndex(clean[start+maxChars/2:end], "\n"); idx >= 0 {
				end = start + maxChars/2 + idx
			}
		}
		piece := strings.TrimSpace(clean[start:end])
		if piece != "" {
			chunks = append(chunks, piece)
		}
		if end <= start {
			start++
		} else {
			start = end
		}
	}
	return chunks
}

func ExtractDocumentPages(pdfHelper *workers.PDFHelper, path string) ([]workers.PDFPageText, int, []workers.TOCEntry) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		return pdfHelper.ExtractPDF(path)
	case ".docx":
		txt, err := workers.ExtractDocxText(path)
		if err == nil && strings.TrimSpace(txt) != "" {
			return []workers.PDFPageText{{Page: 1, Text: strings.TrimSpace(txt)}}, 1, nil
		}
		return nil, 1, nil
	case ".pptx":
		slides, count, err := workers.ExtractPptxSlides(path)
		if err == nil {
			return slides, count, nil
		}
		return nil, 1, nil
	case ".md", ".txt":
		b, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(string(b)) != "" {
			return []workers.PDFPageText{{Page: 1, Text: strings.TrimSpace(string(b))}}, 1, nil
		}
		return nil, 1, nil
	default:
		return nil, 0, nil
	}
}

func loadCoursesYAML(courseDir string) map[string]string {
	out := make(map[string]string)
	b, err := os.ReadFile(filepath.Join(courseDir, "courses.yaml"))
	if err != nil {
		return out
	}
	var raw map[string]any
	if yaml.Unmarshal(b, &raw) != nil {
		return out
	}
	target := raw
	if sub, ok := raw["courses"].(map[string]any); ok {
		target = sub
	}
	for k, v := range target {
		switch tv := v.(type) {
		case string:
			out[strings.ToLower(k)] = tv
		case map[string]any:
			if f, ok := tv["folder"].(string); ok && f != "" {
				out[strings.ToLower(k)] = f
			}
		}
	}
	return out
}

func matchCourseFolder(courseDir string, spec courseSpec, yamlMap map[string]string) string {
	if folder, ok := yamlMap[spec.Slug]; ok {
		cand := folder
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(courseDir, cand)
		}
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	if _, err := os.Stat(courseDir); err != nil {
		return ""
	}
	roots := []string{courseDir}
	arch := filepath.Join(courseDir, "0.archived-courses")
	if st, err := os.Stat(arch); err == nil && st.IsDir() {
		roots = append(roots, arch)
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		var dirs []string
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				dirs = append(dirs, e.Name())
			}
		}
		sort.Strings(dirs)
		for _, name := range dirs {
			low := strings.ToLower(name)
			for _, pat := range spec.FolderPatterns {
				if low == pat || strings.HasPrefix(low, pat) {
					return filepath.Join(root, name)
				}
			}
		}
		for _, name := range dirs {
			low := strings.ToLower(name)
			for _, pat := range spec.FolderPatterns {
				if strings.Contains(low, pat) {
					return filepath.Join(root, name)
				}
			}
		}
	}
	return ""
}

func isExercisePDF(relPath string) bool {
	low := strings.ToLower(relPath)
	if !strings.HasSuffix(low, ".pdf") {
		return false
	}
	if strings.Contains(low, "solution") && !strings.Contains(low, "exam-and-solution") && !strings.Contains(low, "reexam-and-solution") {
		return false
	}
	for _, kw := range []string{"exercise", "exercises/", "problem", "homework", "hw", "exam", "uppgift", "quiz"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

type IndexDocResult struct {
	Status       string
	DocID        int64
	CropsCreated int
	PageCount    int
}

// Document separates CPU-bound extraction from the ordered SQLite writer.
type Document struct {
	Path, RelativePath, SHA256 string
	Size                       int64
	Pages                      []workers.PDFPageText
	PageCount                  int
	TOC                        []workers.TOCEntry
}

func (d *Document) Extract(pdf *workers.PDFHelper) {
	d.Pages, d.PageCount, d.TOC = ExtractDocumentPages(pdf, d.Path)
}

// StoreDocument writes the document and its search index atomically. File reads,
// Python calls and model requests must stay outside the single writer transaction.
func StoreDocument(conn *sql.DB, courseID int, d Document) (IndexDocResult, error) {
	tx, err := conn.Begin()
	if err != nil {
		return IndexDocResult{}, err
	}
	defer tx.Rollback()
	var id int64
	var previous string
	err = tx.QueryRow("SELECT id,sha256 FROM course_documents WHERE course_id=? AND relative_path=?", courseID, d.RelativePath).Scan(&id, &previous)
	if err == nil && previous == d.SHA256 {
		return IndexDocResult{Status: "skipped", DocID: id}, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return IndexDocResult{}, err
	}
	if d.TOC == nil {
		d.TOC = []workers.TOCEntry{}
	}
	toc, _ := json.Marshal(d.TOC)
	abs, absErr := filepath.Abs(d.Path)
	if absErr != nil {
		return IndexDocResult{}, absErr
	}
	status := "added"
	if err == sql.ErrNoRows {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(d.Path)), ".")
		res, e := tx.Exec(`INSERT INTO course_documents
 (course_id,relative_path,abs_path,file_type,sha256,page_count,size_bytes,toc_json,ingested_at)
 VALUES (?,?,?,?,?,?,?,?,?)`, courseID, d.RelativePath, abs, ext, d.SHA256, d.PageCount, d.Size, string(toc), db.UtcNowISO())
		if e != nil {
			return IndexDocResult{}, e
		}
		id, err = res.LastInsertId()
	} else {
		status = "updated"
		_, err = tx.Exec("UPDATE course_documents SET sha256=?,abs_path=?,page_count=?,size_bytes=?,toc_json=?,ingested_at=? WHERE id=?", d.SHA256, abs, d.PageCount, d.Size, string(toc), db.UtcNowISO(), id)
		if err == nil {
			_, err = tx.Exec("DELETE FROM course_passages_fts WHERE doc_id=?", id)
		}
		if err == nil {
			_, err = tx.Exec("DELETE FROM course_passages WHERE course_id=? AND doc_id=?", courseID, id)
		}
	}
	if err != nil {
		return IndexDocResult{}, err
	}
	if len(d.Pages) > 0 {
		insert, e := tx.Prepare(`INSERT INTO course_passages (course_id,doc_id,source_file,page_number,chunk_index,content) VALUES (?,?,?,?,?,?)`)
		if e != nil {
			return IndexDocResult{}, e
		}
		defer insert.Close()
		for _, page := range d.Pages {
			for i, chunk := range chunkText(page.Text, 1200) {
				if _, e = insert.Exec(courseID, id, d.RelativePath, page.Page, i, chunk); e != nil {
					return IndexDocResult{}, e
				}
			}
		}
		_, err = tx.Exec(`INSERT INTO course_passages_fts (content,source_file,course_id,doc_id,page_number,start_sec,passage_id)
 SELECT content,source_file,course_id,doc_id,page_number,start_sec,id FROM course_passages WHERE course_id=? AND doc_id=?`, courseID, id)
		if err != nil {
			return IndexDocResult{}, err
		}
	}
	return IndexDocResult{Status: status, DocID: id, PageCount: d.PageCount}, tx.Commit()
}

func IndexDocumentIntoCourse(
	conn *sql.DB,
	cfg *config.Settings,
	pdfHelper *workers.PDFHelper,
	courseID int,
	courseSlug, filePath, relPath string,
	subtopicIDs []int,
	topicID *int64,
	kcIDs []int,
	autoCropPDFs bool,
) (IndexDocResult, error) {
	fileHash, fileSize, err := SHA256File(filePath)
	if err != nil {
		return IndexDocResult{}, err
	}
	var id int64
	if conn.QueryRow("SELECT id FROM course_documents WHERE course_id=? AND relative_path=? AND sha256=?", courseID, relPath, fileHash).Scan(&id) == nil {
		return IndexDocResult{Status: "skipped", DocID: id}, nil
	}
	d := Document{Path: filePath, RelativePath: relPath, SHA256: fileHash, Size: fileSize}
	d.Extract(pdfHelper)
	result, err := StoreDocument(conn, courseID, d)
	if err != nil || result.Status == "skipped" {
		return result, err
	}
	docID := result.DocID
	nowISO := db.UtcNowISO()
	cropsCreated := 0
	if autoCropPDFs && isExercisePDF(relPath) {
		crops := pdfHelper.CropExercisesAuto(filePath, courseSlug, relPath, cfg.ResolvedCropsDir(), 15)
		var subID *int64
		if len(subtopicIDs) > 0 {
			v := int64(subtopicIDs[0])
			subID = &v
		}
		kcSpan := len(kcIDs)
		if kcSpan > 2 {
			kcSpan = 2
		}
		if kcSpan < 1 {
			kcSpan = 1
		}
		for _, crop := range crops {
			cold := difficulty.ScoreProblemColdStart(crop.RawText, crop.HasFigure, kcSpan, nil)
			hasFig := 0
			if crop.HasFigure {
				hasFig = 1
			}
			pRes, perr := conn.Exec(`
				INSERT OR IGNORE INTO problems (
					course_id, topic_id, subtopic_id, source_type, source_doc_id, source_page,
					title, crop_image_path, has_figure, raw_extracted_text, problem_markdown,
					ocr_status, difficulty_tier, estimated_minutes, review_mode,
					difficulty_score, difficulty_elo, exam_points, subpart_count,
					source_hash, created_at, updated_at
				) VALUES (?, ?, ?, 'pdf_crop', ?, ?, ?, ?, ?, ?, '', 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, courseID, topicID, subID, docID, crop.PageNumber, crop.Title, crop.CropRelPath,
				hasFig, crop.RawText, cold.DifficultyTier, cold.EstimatedMinutes, cold.ReviewMode,
				cold.DifficultyScore, difficulty.TierToBaseElo(cold.DifficultyTier), cold.ExamPoints,
				cold.SubpartCount, crop.SourceHash, nowISO, nowISO)
			if perr == nil {
				if aff, _ := pRes.RowsAffected(); aff > 0 {
					newPID, _ := pRes.LastInsertId()
					cropsCreated++
					if len(kcIDs) > 0 {
						_, _ = conn.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", newPID, kcIDs[0])
					}
				}
			}
		}
	}

	result.CropsCreated = cropsCreated
	return result, nil
}

func attachDefaultReadings(conn *sql.DB, courseID int) {
	type docRow struct {
		id        int
		relPath   string
		fileType  string
		pageCount int
		tocJSON   string
	}
	var docs []docRow
	rows, err := conn.Query("SELECT id, relative_path, file_type, page_count, toc_json FROM course_documents WHERE course_id = ?", courseID)
	if err != nil {
		return
	}
	for rows.Next() {
		var d docRow
		if rows.Scan(&d.id, &d.relPath, &d.fileType, &d.pageCount, &d.tocJSON) == nil {
			docs = append(docs, d)
		}
	}
	_ = rows.Close()
	if len(docs) == 0 {
		return
	}

	textbook := docs[0]
	for _, d := range docs {
		if d.fileType == "pdf" && d.pageCount >= 15 {
			textbook = d
			break
		}
	}
	var slides *docRow
	for i := range docs {
		low := strings.ToLower(docs[i].relPath)
		if strings.Contains(low, "slide") || strings.Contains(low, "lecture") || docs[i].fileType == "pptx" {
			slides = &docs[i]
			break
		}
	}

	var toc []workers.TOCEntry
	_ = json.Unmarshal([]byte(textbook.tocJSON), &toc)
	var sPg, ePg int
	var tbLabel string
	if len(toc) > 0 {
		sPg = toc[0].StartPage
		endCand := toc[0].EndPage
		if sPg+10 < endCand {
			endCand = sPg + 10
		}
		ePg = endCand
		if ePg < sPg {
			ePg = sPg
		}
		if textbook.pageCount > 0 && ePg > textbook.pageCount {
			ePg = textbook.pageCount
		}
		t := toc[0].Title
		if len(t) > 28 {
			t = t[:28]
		}
		tbLabel = fmt.Sprintf("%s (pg %d-%d)", t, sPg, ePg)
	} else {
		sPg = 1
		ePg = textbook.pageCount
		if ePg > 10 {
			ePg = 10
		}
		if ePg < 1 {
			ePg = 1
		}
		stem := strings.TrimSuffix(filepath.Base(textbook.relPath), filepath.Ext(textbook.relPath))
		if len(stem) > 24 {
			stem = stem[:24]
		}
		tbLabel = fmt.Sprintf("%s pg %d-%d", stem, sPg, ePg)
	}

	pRows, err := conn.Query(`
		SELECT p.id FROM problems p
		LEFT JOIN problem_readings pr ON pr.problem_id = p.id
		WHERE p.course_id = ? AND pr.id IS NULL
	`, courseID)
	if err != nil {
		return
	}
	var pids []int
	for pRows.Next() {
		var pid int
		if pRows.Scan(&pid) == nil {
			pids = append(pids, pid)
		}
	}
	_ = pRows.Close()

	for _, pid := range pids {
		_, _ = conn.Exec("INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_page, end_page) VALUES (?, ?, ?, 'pdf_slice', ?, ?)",
			pid, textbook.id, tbLabel, sPg, ePg)
		if slides != nil && slides.id != textbook.id {
			slEnd := slides.pageCount
			if slEnd > 15 {
				slEnd = 15
			}
			if slEnd < 1 {
				slEnd = 1
			}
			_, _ = conn.Exec("INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_page, end_page) VALUES (?, ?, ?, 'slides', 1, ?)",
				pid, slides.id, "Lecture slide: "+filepath.Base(slides.relPath), slEnd)
		}
	}
}

type SyncStats struct {
	CourseDir     string   `json:"course_dir"`
	CoursesSynced int      `json:"courses_synced"`
	FilesAdded    int      `json:"files_added"`
	FilesUpdated  int      `json:"files_updated"`
	FilesSkipped  int      `json:"files_skipped"`
	CropsCreated  int      `json:"crops_created"`
	DrillsSeeded  int      `json:"drills_seeded"`
	Details       []string `json:"details"`
}

func SyncCoursesFromDir(conn *sql.DB, cfg *config.Settings, pdfHelper *workers.PDFHelper, courseDirOverride string, autoCropPDFs bool) (SyncStats, error) {
	_ = cfg.EnsureDirs()
	courseDir := courseDirOverride
	if courseDir == "" {
		courseDir = cfg.ResolvedCourseDir()
	}
	yamlMap := loadCoursesYAML(courseDir)
	nowISO := db.UtcNowISO()

	stats := SyncStats{
		CourseDir: courseDir,
		Details:   []string{},
	}

	for _, spec := range PreinjectedCourses {
		matchedFolder := matchCourseFolder(courseDir, spec, yamlMap)

		var courseID int
		var existingSource string
		err := conn.QueryRow("SELECT id, source_folder FROM courses WHERE slug = ?", spec.Slug).Scan(&courseID, &existingSource)
		if err != nil {
			res, ierr := conn.Exec(`
				INSERT INTO courses (slug, code, title, description, source_folder, notation_sheet, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`, spec.Slug, spec.Code, spec.Title, spec.Description, matchedFolder, spec.NotationSheet, nowISO, nowISO)
			if ierr != nil {
				return stats, ierr
			}
			cid64, _ := res.LastInsertId()
			courseID = int(cid64)
		} else if matchedFolder != "" && matchedFolder != existingSource {
			_, _ = conn.Exec("UPDATE courses SET source_folder = ?, updated_at = ? WHERE id = ?", matchedFolder, nowISO, courseID)
		}

		// Upsert KCs & prereqs
		kcIDBySlug := make(map[string]int)
		var kcIDsList []int
		for _, kspec := range spec.KCs {
			var kid int
			err := conn.QueryRow("SELECT id FROM knowledge_components WHERE course_id = ? AND slug = ?", courseID, kspec.Slug).Scan(&kid)
			if err != nil {
				res, _ := conn.Exec("INSERT INTO knowledge_components (course_id, slug, name) VALUES (?, ?, ?)", courseID, kspec.Slug, kspec.Name)
				kid64, _ := res.LastInsertId()
				kid = int(kid64)
			}
			kcIDBySlug[kspec.Slug] = kid
			kcIDsList = append(kcIDsList, kid)
		}
		for _, kspec := range spec.KCs {
			kid := kcIDBySlug[kspec.Slug]
			for _, pr := range kspec.Prereqs {
				if prID, ok := kcIDBySlug[pr]; ok {
					_, _ = conn.Exec("INSERT OR IGNORE INTO kc_prereqs (kc_id, prereq_kc_id) VALUES (?, ?)", kid, prID)
				}
			}
		}

		// Upsert Topics & Subtopics
		subtopicIDBySlug := make(map[string]int)
		var subIDsList []int
		var firstTopicID *int64
		for tIdx, tspec := range spec.Topics {
			var tid int
			err := conn.QueryRow("SELECT id FROM topics WHERE course_id = ? AND slug = ?", courseID, tspec.Slug).Scan(&tid)
			if err != nil {
				res, _ := conn.Exec("INSERT INTO topics (course_id, slug, title, description, order_index) VALUES (?, ?, ?, ?, ?)",
					courseID, tspec.Slug, tspec.Title, tspec.Description, tIdx)
				tid64, _ := res.LastInsertId()
				tid = int(tid64)
			}
			if firstTopicID == nil {
				v := int64(tid)
				firstTopicID = &v
			}
			for sIdx, sspec := range tspec.Subtopics {
				var sid int
				err := conn.QueryRow("SELECT id FROM subtopics WHERE course_id = ? AND slug = ?", courseID, sspec.Slug).Scan(&sid)
				if err != nil {
					res, _ := conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title, order_index, formula_notes) VALUES (?, ?, ?, ?, ?, ?)",
						courseID, tid, sspec.Slug, sspec.Title, sIdx, sspec.FormulaNotes)
					sid64, _ := res.LastInsertId()
					sid = int(sid64)
				}
				subtopicIDBySlug[sspec.Slug] = sid
				subIDsList = append(subIDsList, sid)
			}
		}

		// Seed deterministic starter drills
		for _, drill := range drills.GenerateStarterDrillsForCourse(spec.Slug) {
			var existingPID int
			if conn.QueryRow("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", courseID, drill.SourceHash).Scan(&existingPID) == nil {
				continue
			}
			var subID *int64
			tID := firstTopicID
			if sid, ok := subtopicIDBySlug[drill.SubtopicSlug]; ok {
				sv := int64(sid)
				subID = &sv
				var lt int64
				if conn.QueryRow("SELECT topic_id FROM subtopics WHERE id = ?", sid).Scan(&lt) == nil {
					tID = &lt
				}
			}

			detJSON, _ := json.Marshal(drill.DeterministicAnswer)
			stepsJSON, _ := json.Marshal(drill.Steps)
			equivsJSON, _ := json.Marshal(drill.AcceptableEquivalents)
			rubricJSON, _ := json.Marshal(drill.Rubric)

			resP, err := conn.Exec(`
				INSERT INTO problems (
					course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
					ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
					difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
					drill_family, source_hash, created_at, updated_at
				) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, ?, ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
			`, courseID, tID, subID, drill.Title, drill.ProblemMarkdown, drill.ChapterNotation,
				drill.DifficultyTier, drill.EstimatedMinutes, drill.DifficultyScore, difficulty.TierToBaseElo(drill.DifficultyTier),
				string(detJSON), drill.DrillFamily, drill.SourceHash, nowISO, nowISO)
			if err == nil {
				pid64, _ := resP.LastInsertId()
				pid := int(pid64)
				for idxK, ks := range drill.KCSlugs {
					if kid, ok := kcIDBySlug[ks]; ok {
						role := "prerequisite"
						if idxK == len(drill.KCSlugs)-1 {
							role = "primary"
						}
						_, _ = conn.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, ?)", pid, kid, role)
					}
				}
				_, _ = conn.Exec(`
					INSERT INTO reference_solutions (
						problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
						steps_json, final_answer, acceptable_equivalents_json, rubric_json,
						sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
					) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
				`, pid, drill.SolutionMarkdown, string(stepsJSON), drill.FinalAnswer, string(equivsJSON),
					string(rubricJSON), drill.SympyCode, nowISO, nowISO)
				stats.DrillsSeeded++
			}
		}

		if matchedFolder != "" {
			var filePaths []string
			_ = filepath.WalkDir(matchedFolder, func(path string, d fs.DirEntry, werr error) error {
				if werr != nil {
					return nil
				}
				if d.IsDir() {
					if d.Name() != filepath.Base(matchedFolder) && strings.HasPrefix(d.Name(), ".") {
						return filepath.SkipDir
					}
					return nil
				}
				if !SupportedExtensions[strings.ToLower(filepath.Ext(d.Name()))] {
					return nil
				}
				filePaths = append(filePaths, path)
				return nil
			})
			sort.Strings(filePaths)
			for _, fp := range filePaths {
				rel, err := filepath.Rel(matchedFolder, fp)
				if err != nil {
					continue
				}
				res, err := IndexDocumentIntoCourse(conn, cfg, pdfHelper, courseID, spec.Slug, fp, filepath.ToSlash(rel), subIDsList, firstTopicID, kcIDsList, autoCropPDFs)
				if err != nil {
					continue
				}
				switch res.Status {
				case "added":
					stats.FilesAdded++
				case "updated":
					stats.FilesUpdated++
				default:
					stats.FilesSkipped++
				}
				stats.CropsCreated += res.CropsCreated
			}
			attachDefaultReadings(conn, courseID)
			stats.Details = append(stats.Details, fmt.Sprintf("%s: synced from %s", spec.Code, filepath.Base(matchedFolder)))
		} else {
			stats.Details = append(stats.Details, fmt.Sprintf("%s: pre-injected starter hierarchy & drills", spec.Code))
		}

		if err := mastery.RecomputeCourseRollups(conn, courseID, 0.0); err != nil {
			return stats, err
		}
		stats.CoursesSynced++
	}
	return stats, nil
}

type PassageMatch struct {
	SourceFile string
	PageNumber int
	StartSec   *float64
	Content    string
}

var tokenRe = regexp.MustCompile(`[A-Za-z0-9_]{3,}`)

func SearchCoursePassagesFTS5(conn *sql.DB, courseID int, queryText string, limit int) []PassageMatch {
	if limit <= 0 {
		limit = 5
	}
	rawTokens := tokenRe.FindAllString(queryText, -1)
	seen := make(map[string]bool)
	var terms []string
	for _, t := range rawTokens {
		lt := strings.ToLower(t)
		if !seen[lt] {
			seen[lt] = true
			terms = append(terms, fmt.Sprintf(`"%s"`, lt))
			if len(terms) >= 14 {
				break
			}
		}
	}

	readRows := func(rows *sql.Rows, err error) []PassageMatch {
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []PassageMatch
		for rows.Next() {
			var m PassageMatch
			var ss sql.NullFloat64
			if rows.Scan(&m.SourceFile, &m.PageNumber, &ss, &m.Content) == nil {
				if ss.Valid {
					v := ss.Float64
					m.StartSec = &v
				}
				out = append(out, m)
			}
		}
		return out
	}

	if len(terms) > 0 {
		ftsQuery := strings.Join(terms, " OR ")
		matches := readRows(conn.Query(`
			SELECT source_file, page_number, start_sec, content
			FROM course_passages_fts
			WHERE course_passages_fts MATCH ? AND course_id = ?
			ORDER BY bm25(course_passages_fts)
			LIMIT ?
		`, ftsQuery, courseID, limit))
		if len(matches) > 0 {
			return matches
		}
	}

	return readRows(conn.Query("SELECT source_file, page_number, start_sec, content FROM course_passages WHERE course_id = ? LIMIT ?", courseID, limit))
}
