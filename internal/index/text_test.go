package index

import (
	"regexp"
	"testing"
)

func TestFirstSentence(t *testing.T) {
	ticket := regexp.MustCompile(defaultTicketPrefix)
	for doc, want := range map[string]string{
		"Adds numbers. Then more.":               "Adds numbers.",
		"Formats money, e.g. $1.50. Rounds.":     "Formats money, e.g. $1.50.",
		"Handles tabs, i.e. the \\t rune. More.": "Handles tabs, i.e. the \\t rune.",
		"Strips commas, etc. from text. More.":   "Strips commas, etc. from text.",
		"Strips commas, etc. Returns text.":      "Strips commas, etc.",
		"Compares a vs. b. More.":                "Compares a vs. b.",
		"Formats U.S. phone numbers. More.":      "Formats U.S. phone numbers.",
		"Returns `x.` More.":                     "Returns `x.`",
		"Is this staff (or admin?) More.":        "Is this staff (or admin?)",
		"Reads a file.txt from disk":             "Reads a file.txt from disk",
		"No full stop\n\nSecond paragraph.":      "No full stop",
		"Wraps over\n  two lines. More.":         "Wraps over two lines.",
		"-----\nHelpers for text\n-----\nMore":   "Helpers for text",
		"PROJ-123: Fixes the thing.":             "Fixes the thing.",
		"(PROJ-123) - Fixes the thing.":          "Fixes the thing.",
		"PROJ-123":                               "",
		"UTF-8 text decoder.":                    "UTF-8 text decoder.",
		"SHA-256 of a file.":                     "SHA-256 of a file.",
		"PROJ-123 - Fixes it.":                   "Fixes it.",
		"-----":                                  "",
		"":                                       "",
	} {
		if got := firstSentence(doc, ticket); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", doc, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit int
		want  string
	}{{"short", 5, "short"}, {"longer", 5, "long…"}, {"abc def", 5, "abc…"}, {"ééééé", 4, "ééé…"}} {
		if got := truncate(c.in, c.limit); got != c.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", c.in, c.limit, got, c.want)
		}
	}
}

func TestTidySignature(t *testing.T) {
	for in, want := range map[string]string{
		"f(\n  a,\n  b,\n)":       "f(a, b)",
		"f({\n  a,\n  b,\n}: P)":  "f({ a, b }: P)",
		"f(x=(1,))":               "f(x=(1,))",
		"f(\n\titems []T,\n) []T": "f(items []T) []T",
	} {
		if got := tidySignature(in); got != want {
			t.Errorf("tidySignature(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGlobs(t *testing.T) {
	for _, c := range []struct {
		glob, file string
		want       bool
	}{
		{"*.gen.ts", "a/b/x.gen.ts", true},
		{"*.gen.ts", "x.gen.ts", true},
		{"**/tests/**", "tests/a.py", true},
		{"**/tests/**", "a/tests/b/c.py", true},
		{"**/tests/**", "a/mytests/c.py", false},
		{"src/*.ts", "src/a/b.ts", false},
		{"./src/{a,b}.ts", "src/b.ts", true},
		{"**/[id].ts", "app/[id].ts", true},
	} {
		re, err := compileGlobs([]string{c.glob})
		if err != nil {
			t.Fatal(err)
		}
		if got := re.MatchString(c.file); got != c.want {
			t.Errorf("%s on %s = %v, want %v", c.glob, c.file, got, c.want)
		}
	}
}
