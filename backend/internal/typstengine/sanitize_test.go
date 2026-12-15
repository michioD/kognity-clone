package typstengine

import (
	"strings"
	"testing"
)

func TestSanitizeHexBinaryAndLaTeX(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "(a) $0b0010_1101$\n(b) $0b1111_0000$",
			want: `(a) $mono("0b0010_1101")$` + "\n\n" + `(b) $mono("0b1111_0000")$`,
		},
		{
			in:   "(a) $0x10 + 0x08$\n(b) $0x7FFF0010 - 0x08$",
			want: `(a) $mono("0x10") + mono("0x08")$` + "\n\n" + `(b) $mono("0x7FFF0010") - mono("0x08")$`,
		},
		{
			in:   "Binary: $b_7 b_6 b_5 b_4 _ b_3 b_2 b_1 b_0$; Hex: $0-9, A-F$.",
			want: `Binary: $b_7 b_6 b_5 b_4 "_" b_3 b_2 b_1 b_0$; Hex: $0-9, A-F$.`,
		},
		{
			in:   `Compute $\frac{\lambda}{\mu} \cdot \text{rate}$`,
			want: `Compute $((lambda)/(mu)) dot.op "rate"$`,
		},
		{
			in:   "# Exercise 1\nUse `0x10` in assembly.",
			want: "= Exercise 1\n\nUse `0x10` in assembly.",
		},
		{
			in:   `Already quoted $"0x10"$ stays intact`,
			want: `Already quoted $"0x10"$ stays intact`,
		},
	}

	for _, tc := range cases {
		got := Sanitize(tc.in)
		if got != tc.want {
			t.Errorf("Sanitize(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
	}
}

func TestExtractAndQuoteUnknownVars(t *testing.T) {
	stderr := `error: unknown variable: RAX
  ┌─ ../../../../tmp/kognity-typst-123/input.typ:3:9
error: unknown variable: ZF
error: unknown variable: SF`

	vars := ExtractUnknownVars(stderr)
	if len(vars) != 3 || vars[0] != "RAX" || vars[1] != "ZF" || vars[2] != "SF" {
		t.Fatalf("unexpected extracted vars: %v", vars)
	}

	src := "Suppose $RAX = 0x14$. What are $RAX$, $ZF$, and $SF$? Keep `RAX` in code."
	repaired := QuoteUnknownVars(Sanitize(src), vars)
	if !strings.Contains(repaired, `$"RAX" = mono("0x14")$`) {
		t.Fatalf("expected RAX quoted and 0x14 wrapped: %s", repaired)
	}
	if !strings.Contains(repaired, `$"ZF"$`) || !strings.Contains(repaired, `$"SF"$`) {
		t.Fatalf("expected ZF and SF quoted: %s", repaired)
	}
	if !strings.Contains(repaired, "Keep `RAX` in code.") {
		t.Fatalf("expected inline code span untouched: %s", repaired)
	}
	if cleaned := CleanError(stderr); strings.Contains(cleaned, "kognity-typst-") {
		t.Fatalf("expected temp path stripped, got: %s", cleaned)
	}
}
