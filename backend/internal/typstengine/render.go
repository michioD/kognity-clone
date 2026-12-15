package typstengine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnsafeSource     = errors.New("Imports and file access are unavailable in Typst sheets")
	ErrCompilerNotFound = errors.New("Typst compiler is not installed")
)

const maxCacheEntries = 512

type Renderer struct {
	mu    sync.RWMutex
	cache map[string][]byte
	order []string
}

func NewRenderer() *Renderer {
	return &Renderer{
		cache: make(map[string][]byte, 64),
	}
}

func ValidateSafe(source string) error {
	lowered := strings.ToLower(source)
	for _, word := range []string{"#import", "#include", "#read", "#eval", "@preview", "@local"} {
		if strings.Contains(lowered, word) {
			return ErrUnsafeSource
		}
	}
	return nil
}

func (r *Renderer) cacheKey(source, theme string) string {
	h := sha256.Sum256([]byte(theme + "\x00" + source))
	return hex.EncodeToString(h[:])
}

func (r *Renderer) getCached(key string) ([]byte, bool) {
	r.mu.RLock()
	svg, ok := r.cache[key]
	r.mu.RUnlock()
	return svg, ok
}

func (r *Renderer) putCached(key string, svg []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.cache[key]; exists {
		r.cache[key] = svg
		return
	}
	if len(r.order) >= maxCacheEntries {
		evict := r.order[0]
		r.order = r.order[1:]
		delete(r.cache, evict)
	}
	r.cache[key] = svg
	r.order = append(r.order, key)
}

func preamble(theme string) string {
	ink := "#1e293b"
	if strings.EqualFold(theme, "dark") {
		ink = "#e2e8f0"
	}
	return fmt.Sprintf(
		"#set page(width: 460pt, height: auto, margin: (x: 2pt, y: 6pt), fill: none)\n#set text(size: 13pt, fill: rgb(%q))\n#set par(leading: 0.65em, spacing: 0.75em)\n",
		ink,
	)
}

// RenderSVG sanitizes, compiles (with automatic self-healing passes for unknown
// Typst math variables), caches, and returns SVG bytes.
func (r *Renderer) RenderSVG(ctx context.Context, source, theme string) ([]byte, error) {
	if err := ValidateSafe(source); err != nil {
		return nil, err
	}
	if theme != "dark" {
		theme = "light"
	}
	key := r.cacheKey(source, theme)
	if svg, ok := r.getCached(key); ok {
		return svg, nil
	}

	dir, err := os.MkdirTemp("", "kognity-typst-*")
	if err != nil {
		return nil, fmt.Errorf("Cannot prepare renderer")
	}
	defer os.RemoveAll(dir)

	input := filepath.Join(dir, "input.typ")
	output := filepath.Join(dir, "output.svg")
	pre := preamble(theme)

	current := Sanitize(source)
	var lastStderr string
	snakeTried := false

	for pass := 0; pass < 5; pass++ {
		if err := os.WriteFile(input, []byte(pre+current), 0600); err != nil {
			return nil, fmt.Errorf("Cannot prepare source")
		}
		compileCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cmd := exec.CommandContext(compileCtx, "typst", "compile", "--root", dir, "--format", "svg", input, output)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CACHE_HOME=" + dir}
		out, err := cmd.CombinedOutput()
		cancel()
		if err == nil {
			svg, readErr := os.ReadFile(output)
			if readErr != nil {
				return nil, fmt.Errorf("Cannot read rendered output")
			}
			r.putCached(key, svg)
			return svg, nil
		}
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return nil, ErrCompilerNotFound
		}
		lastStderr = string(out)

		if unknown := ExtractUnknownVars(lastStderr); len(unknown) > 0 {
			repaired := QuoteUnknownVars(current, unknown)
			if repaired != current {
				current = repaired
				continue
			}
		}
		if !snakeTried {
			snakeTried = true
			repaired := QuoteSnakeCaseInMath(current)
			if repaired != current {
				current = repaired
				continue
			}
		}
		break
	}
	return nil, fmt.Errorf("Typst could not render this source: %s", CleanError(lastStderr))
}
