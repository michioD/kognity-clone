package typstengine

import (
	"regexp"
	"strings"
)

var (
	mdHeadingRe    = regexp.MustCompile(`(?m)^(#{1,6})[ \t]+(.+)$`)
	hexLiteralRe   = regexp.MustCompile(`\b0[xX][0-9A-Fa-f][0-9A-Fa-f_]*\b`)
	binLiteralRe   = regexp.MustCompile(`\b0[bB][01][01_]*\b`)
	latexFracRe    = regexp.MustCompile(`\\frac\{([^{}]+)\}\{([^{}]+)\}`)
	latexTextRe    = regexp.MustCompile(`\\(?:text|mathrm|operatorname|mbox)\{([^{}]*)\}`)
	latexMonoRe    = regexp.MustCompile(`\\(?:texttt|mathtt)\{([^{}]*)\}`)
	latexBoldRe    = regexp.MustCompile(`\\(?:mathbf|boldsymbol|textbf)\{([^{}]*)\}`)
	latexSqrtRe    = regexp.MustCompile(`\\sqrt\{([^{}]+)\}`)
	latexCmdRe     = regexp.MustCompile(`\\([A-Za-z]+|[_%])`)
	bareUnderRe    = regexp.MustCompile(`(^|\s)_(\s|$)`)
	snakeIdentRe   = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)+\b`)
	unknownVarRe   = regexp.MustCompile(`error:\s*unknown variable:\s*([A-Za-z_][A-Za-z0-9_-]*)`)
	tempPathNoiseR = regexp.MustCompile(`(?:\.\./)+tmp/kognity-typst-[^/]+/input\.typ:`)
	singleNewlineR = regexp.MustCompile(`([^\n])\n([^\n])`)
)

var latexSymbolMap = map[string]string{
	"alpha":      "alpha",
	"beta":       "beta",
	"gamma":      "gamma",
	"delta":      "delta",
	"epsilon":    "epsilon",
	"varepsilon": "epsilon.alt",
	"zeta":       "zeta",
	"eta":        "eta",
	"theta":      "theta",
	"vartheta":   "theta.alt",
	"iota":       "iota",
	"kappa":      "kappa",
	"lambda":     "lambda",
	"mu":         "mu",
	"nu":         "nu",
	"xi":         "xi",
	"pi":         "pi",
	"rho":        "rho",
	"sigma":      "sigma",
	"tau":        "tau",
	"upsilon":    "upsilon",
	"phi":        "phi",
	"varphi":     "phi.alt",
	"chi":        "chi",
	"psi":        "psi",
	"omega":      "omega",
	"Gamma":      "Gamma",
	"Delta":      "Delta",
	"Theta":      "Theta",
	"Lambda":     "Lambda",
	"Xi":         "Xi",
	"Pi":         "Pi",
	"Sigma":      "Sigma",
	"Phi":        "Phi",
	"Psi":        "Psi",
	"Omega":      "Omega",
	"infty":      "infinity",
	"cdot":       "dot.op",
	"times":      "times",
	"pm":         "plus.minus",
	"mp":         "minus.plus",
	"le":         "<=",
	"leq":        "<=",
	"ge":         ">=",
	"geq":        ">=",
	"ne":         "!=",
	"neq":        "!=",
	"approx":     "approx",
	"equiv":      "equiv",
	"sim":        "tilde.op",
	"to":         "->",
	"rightarrow": "->",
	"leftarrow":  "<-",
	"Rightarrow": "=>",
	"Leftarrow":  "<=",
	"iff":        "<=>",
	"in":         "in",
	"notin":      "in.not",
	"subset":     "subset",
	"subseteq":   "subset.eq",
	"cup":        "union",
	"cap":        "inter",
	"sum":        "sum",
	"prod":       "product",
	"int":        "integral",
	"partial":    "diff",
	"nabla":      "nabla",
	"dots":       "dots",
	"ldots":      "dots",
	"cdots":      "dots.c",
	"forall":     "forall",
	"exists":     "exists",
	"neg":        "not",
	"land":       "and",
	"lor":        "or",
	"left":       "",
	"right":      "",
	"_":          `"_"`,
	"%":          `"%"`,
}

// Sanitize normalizes common LLM/LaTeX mistakes in Typst markup while preserving
// code fences, inline raw spans, and already-quoted math strings.
func Sanitize(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	// Convert Markdown-style headings (# Title -> = Title) and preserve single line breaks outside code fences.
	out := transformOutsideCode(src, func(seg string) string {
		seg = mdHeadingRe.ReplaceAllStringFunc(seg, func(m string) string {
			sub := mdHeadingRe.FindStringSubmatch(m)
			if len(sub) < 3 {
				return m
			}
			return strings.Repeat("=", len(sub[1])) + " " + sub[2]
		})
		seg = transformMathBlocks(seg, sanitizeMathExpr)
		// Typst treats single \n as a space; promote single \n to \n\n so (a), (b), (c) render on separate lines.
		for {
			next := singleNewlineR.ReplaceAllString(seg, "$1\n\n$2")
			if next == seg {
				break
			}
			seg = next
		}
		return seg
	})
	return out
}

// QuoteUnknownVars quotes every unquoted occurrence of the reported unknown
// Typst identifiers inside $...$ math blocks.
func QuoteUnknownVars(src string, vars []string) string {
	if len(vars) == 0 {
		return src
	}
	varSet := make(map[string]bool, len(vars))
	for _, v := range vars {
		if v != "" {
			varSet[v] = true
		}
	}
	return transformOutsideCode(src, func(seg string) string {
		return transformMathBlocks(seg, func(expr string) string {
			return transformOutsideMathStrings(expr, func(part string) string {
				return quoteIdentifiers(part, varSet)
			})
		})
	})
}

// QuoteSnakeCaseInMath quotes multi-segment snake_case tokens (like sys_write)
// inside math blocks as a secondary auto-repair pass when compilation fails.
func QuoteSnakeCaseInMath(src string) string {
	return transformOutsideCode(src, func(seg string) string {
		return transformMathBlocks(seg, func(expr string) string {
			return transformOutsideMathStrings(expr, func(part string) string {
				return snakeIdentRe.ReplaceAllStringFunc(part, func(tok string) string {
					// Preserve simple single-letter subscript patterns like x_0 or b_7
					if idx := strings.IndexByte(tok, '_'); idx == 1 && strings.Count(tok, "_") == 1 {
						return tok
					}
					return `mono("` + tok + `")`
				})
			})
		})
	})
}

// ExtractUnknownVars parses Typst compiler stderr for "unknown variable: <name>".
func ExtractUnknownVars(stderr string) []string {
	matches := unknownVarRe.FindAllStringSubmatch(stderr, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		if len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// CleanError removes temporary filesystem path prefixes from Typst diagnostics.
func CleanError(stderr string) string {
	cleaned := tempPathNoiseR.ReplaceAllString(stderr, "line ")
	return strings.TrimSpace(cleaned)
}

func sanitizeMathExpr(expr string) string {
	return transformOutsideMathStrings(expr, func(part string) string {
		// 1. Hex & binary literals -> mono("0x...") / mono("0b...")
		part = hexLiteralRe.ReplaceAllString(part, `mono("$0")`)
		part = binLiteralRe.ReplaceAllString(part, `mono("$0")`)

		// 2. LaTeX wrapper macros
		for i := 0; i < 3; i++ {
			next := latexFracRe.ReplaceAllString(part, "(($1)/($2))")
			next = latexSqrtRe.ReplaceAllString(next, "sqrt($1)")
			if next == part {
				break
			}
			part = next
		}
		part = latexTextRe.ReplaceAllString(part, `"$1"`)
		part = latexMonoRe.ReplaceAllString(part, `mono("$1")`)
		part = latexBoldRe.ReplaceAllString(part, `bold($1)`)

		// 3. Common LaTeX commands -> Typst equivalents
		part = latexCmdRe.ReplaceAllStringFunc(part, func(m string) string {
			key := m[1:]
			if repl, ok := latexSymbolMap[key]; ok {
				return repl
			}
			return m
		})

		// 4. Bare space-delimited underscore inside math (e.g. $b_4 _ b_3$) -> "_"
		part = bareUnderRe.ReplaceAllString(part, `${1}"_"${2}`)
		return part
	})
}

func quoteIdentifiers(part string, varSet map[string]bool) string {
	var b strings.Builder
	b.Grow(len(part) + 16)
	i := 0
	for i < len(part) {
		ch := part[i]
		if isIdentStart(ch) {
			j := i + 1
			for j < len(part) && isIdentCont(part[j]) {
				j++
			}
			tok := part[i:j]
			if varSet[tok] {
				b.WriteByte('"')
				b.WriteString(tok)
				b.WriteByte('"')
			} else {
				b.WriteString(tok)
			}
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentCont(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9') || c == '-'
}

// transformOutsideCode applies fn only to slices outside ```...``` and `...`.
func transformOutsideCode(src string, fn func(string) string) string {
	var b strings.Builder
	b.Grow(len(src))
	plainStart := 0
	i := 0
	for i < len(src) {
		if src[i] == '`' {
			ticks := 0
			for i+ticks < len(src) && src[i+ticks] == '`' {
				ticks++
			}
			delim := strings.Repeat("`", ticks)
			closeIdx := strings.Index(src[i+ticks:], delim)
			if closeIdx >= 0 {
				if i > plainStart {
					b.WriteString(fn(src[plainStart:i]))
				}
				end := i + ticks + closeIdx + ticks
				b.WriteString(src[i:end])
				i = end
				plainStart = i
				continue
			}
			i += ticks
			continue
		}
		i++
	}
	if plainStart < len(src) {
		b.WriteString(fn(src[plainStart:]))
	}
	return b.String()
}

// transformMathBlocks finds $...$ blocks (respecting \$ escapes) and transforms their contents.
func transformMathBlocks(src string, fn func(string) string) string {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	for i < len(src) {
		if src[i] == '\\' && i+1 < len(src) && src[i+1] == '$' {
			b.WriteString(`\$`)
			i += 2
			continue
		}
		if src[i] == '$' {
			// Find closing unescaped $
			j := i + 1
			inStr := false
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == '"' {
					inStr = !inStr
					j++
					continue
				}
				if src[j] == '$' && !inStr {
					break
				}
				j++
			}
			if j < len(src) && src[j] == '$' {
				inner := src[i+1 : j]
				b.WriteByte('$')
				b.WriteString(fn(inner))
				b.WriteByte('$')
				i = j + 1
				continue
			}
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

// transformOutsideMathStrings applies fn to parts of a math expression outside "...".
func transformOutsideMathStrings(expr string, fn func(string) string) string {
	var b strings.Builder
	b.Grow(len(expr))
	plainStart := 0
	i := 0
	for i < len(expr) {
		if expr[i] == '"' {
			j := i + 1
			for j < len(expr) {
				if expr[j] == '\\' && j+1 < len(expr) {
					j += 2
					continue
				}
				if expr[j] == '"' {
					break
				}
				j++
			}
			if j < len(expr) && expr[j] == '"' {
				if i > plainStart {
					b.WriteString(fn(expr[plainStart:i]))
				}
				b.WriteString(expr[i : j+1])
				i = j + 1
				plainStart = i
				continue
			}
		}
		i++
	}
	if plainStart < len(expr) {
		b.WriteString(fn(expr[plainStart:]))
	}
	return b.String()
}
