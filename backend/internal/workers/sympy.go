package workers

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type SymPyResult struct {
	Passed    bool    `json:"passed"`
	Stdout    string  `json:"stdout"`
	Error     string  `json:"error"`
	TimedOut  bool    `json:"timed_out"`
	LatencyMs float64 `json:"latency_ms"`
}

type SymPyVerifier interface {
	VerifyScript(code string, timeout time.Duration) SymPyResult
	CheckEquivalence(userExpr, refExpr string, timeout time.Duration) bool
}

var forbiddenImportRe = regexp.MustCompile(`(?m)\b(?:import|from)\s+(os|sys|subprocess|socket|pathlib|shutil|ctypes|importlib|multiprocessing|threading|pty|fcntl|resource|signal|urllib|http|httpx|requests)\b`)
var forbiddenCallRe = regexp.MustCompile(`\b(open|exec|eval|__import__|compile|input|breakpoint)\s*\(`)
var forbiddenAttrRe = regexp.MustCompile(`\b(__subclasses__|__globals__|__builtins__|__code__|__closure__|__import__|__mro__|__bases__)\b`)

func ValidateSymPySafety(code string) string {
	if m := forbiddenImportRe.FindStringSubmatch(code); len(m) > 1 {
		return fmt.Sprintf("Security violation: forbidden import '%s'", m[1])
	}
	if m := forbiddenCallRe.FindStringSubmatch(code); len(m) > 1 {
		return fmt.Sprintf("Security violation: forbidden call '%s()'", m[1])
	}
	if m := forbiddenAttrRe.FindStringSubmatch(code); len(m) > 1 {
		return fmt.Sprintf("Security violation: forbidden attribute '%s'", m[1])
	}
	return ""
}

type WarmSymPyWorker struct {
	pythonBin  string
	scriptPath string

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
}

func NewWarmSymPyWorker(pythonBin, workersDir string) *WarmSymPyWorker {
	return &WarmSymPyWorker{
		pythonBin:  pythonBin,
		scriptPath: filepath.Join(workersDir, "sympy_worker.py"),
	}
}

func (w *WarmSymPyWorker) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ensureRunningLocked()
}

func (w *WarmSymPyWorker) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.killLocked()
}

func (w *WarmSymPyWorker) killLocked() {
	if w.stdin != nil {
		_ = w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
	}
	w.cmd = nil
	w.reader = nil
}

func (w *WarmSymPyWorker) ensureRunningLocked() error {
	if w.cmd != nil && w.cmd.Process != nil {
		return nil
	}
	w.killLocked()

	cmd := exec.Command(w.pythonBin, "-I", "-u", w.scriptPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	reader := bufio.NewReader(stdout)
	readyCh := make(chan error, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			readyCh <- err
			return
		}
		var hs map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &hs); err != nil {
			readyCh <- err
			return
		}
		if ok, _ := hs["ready"].(bool); !ok {
			readyCh <- errors.New("warm sympy worker handshake failed")
			return
		}
		readyCh <- nil
	}()

	select {
	case err := <-readyCh:
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return err
		}
	case <-time.After(12 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return errors.New("warm sympy worker timed out during startup")
	}

	w.cmd = cmd
	w.stdin = stdin
	w.reader = reader
	return nil
}

func (w *WarmSymPyWorker) sendRequest(payload map[string]any, timeout time.Duration) SymPyResult {
	t0 := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := w.ensureRunningLocked(); err != nil {
		return SymPyResult{
			Passed:    false,
			Error:     err.Error(),
			LatencyMs: float64(time.Since(t0).Milliseconds()),
		}
	}

	rawReq, _ := json.Marshal(payload)
	rawReq = append(rawReq, '\n')

	if _, err := w.stdin.Write(rawReq); err != nil {
		w.killLocked()
		if err2 := w.ensureRunningLocked(); err2 != nil {
			return SymPyResult{Passed: false, Error: err2.Error(), LatencyMs: float64(time.Since(t0).Milliseconds())}
		}
		if _, err2 := w.stdin.Write(rawReq); err2 != nil {
			return SymPyResult{Passed: false, Error: err2.Error(), LatencyMs: float64(time.Since(t0).Milliseconds())}
		}
	}

	type lineResp struct {
		line string
		err  error
	}
	ch := make(chan lineResp, 1)
	go func(r *bufio.Reader) {
		ln, err := r.ReadString('\n')
		ch <- lineResp{line: ln, err: err}
	}(w.reader)

	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	select {
	case resp := <-ch:
		elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
		if resp.err != nil {
			w.killLocked()
			_ = w.ensureRunningLocked()
			return SymPyResult{
				Passed:    false,
				Error:     "Warm SymPy worker exited unexpectedly (auto-restarted)",
				LatencyMs: elapsedMs,
			}
		}
		var out SymPyResult
		if err := json.Unmarshal([]byte(strings.TrimSpace(resp.line)), &out); err != nil {
			return SymPyResult{Passed: false, Error: err.Error(), LatencyMs: elapsedMs}
		}
		out.LatencyMs = elapsedMs
		return out
	case <-time.After(timeout):
		elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
		w.killLocked()
		_ = w.ensureRunningLocked()
		return SymPyResult{
			Passed:    false,
			Error:     fmt.Sprintf("SymPy verification timed out after %.1fs", timeout.Seconds()),
			TimedOut:  true,
			LatencyMs: elapsedMs,
		}
	}
}

func (w *WarmSymPyWorker) VerifyScript(code string, timeout time.Duration) SymPyResult {
	clean := strings.TrimSpace(code)
	if clean == "" {
		return SymPyResult{Passed: false, Error: "Empty verification script"}
	}
	if strings.Contains(clean, "# NON_SYMBOLIC") {
		return SymPyResult{Passed: true, Stdout: "NON_SYMBOLIC", LatencyMs: 0.1}
	}
	if secErr := ValidateSymPySafety(clean); secErr != "" {
		return SymPyResult{Passed: false, Error: secErr}
	}
	return w.sendRequest(map[string]any{"op": "verify", "code": clean}, timeout)
}

func (w *WarmSymPyWorker) CheckEquivalence(userExpr, refExpr string, timeout time.Duration) bool {
	if strings.TrimSpace(userExpr) == "" || strings.TrimSpace(refExpr) == "" {
		return false
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	res := w.sendRequest(map[string]any{"op": "equiv", "user_expr": userExpr, "ref_expr": refExpr}, timeout)
	return res.Passed
}
