package index

import (
	"regexp"
	"testing"
)

func TestCustomTicketPattern(t *testing.T) {
	ticket := regexp.MustCompile(`\(?ACME-\d+\)?:?\s*`)
	if got := firstSentence("ACME-12: Keeps it (ACME-9) current. More.", ticket); got != "Keeps it current." {
		t.Errorf("got %q", got)
	}
}

func TestFitSignature(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit int
		want  string
	}{
		{"short(a int) int", 200, "short(a int) int"},
		{"Grid({ files, maxFiles = 100, maxBytes = 20 * 1024 * 1024, onPick }: GridProps): JSX.Element", 70,
			"Grid({ files, maxFiles, maxBytes, onPick }: GridProps): JSX.Element"},
		{"list_orders(p_from timestamp with time zone, p_owner uuid DEFAULT NULL::uuid, p_limit integer DEFAULT 50) → TABLE(id uuid)", 90,
			"list_orders(p_from timestamptz, p_owner uuid, p_limit integer) → TABLE(id uuid)"},
		{"render(x: int = 5, cb = () => {}, m = new Map<string, number>(), s = 'a,b') -> None", 60,
			"render(x: int, cb, m, s) -> None"},
		{"Upload(props: { accept: Record<string, string[]>; maxSize: number; label: string }): Element", 40,
			"Upload(props: {…}): Element"},
		{"(*Store).Put(ctx context.Context, key string, body []byte, opts ...Option) (int, error)", 60,
			"(*Store).Put(ctx context.Context, key string…) (int, error)"},
		{"a == b(x >= 1, y = 2)", 18, "a == b(x >= 1, y)"},
		{`const languages: Language[] = [ { code: "ar-SA", label: "Arabic" }, { code: "cs-CZ", label: "Czech" } ]`, 50,
			`const languages: Language[] = [ { code: "ar-SA",…`},
		{`var ErrClosed = errors.New("the connection to the server was closed")`, 40, `var ErrClosed = errors.New("the connect…`},
	} {
		if got := fitSignature(c.in, c.limit); got != c.want {
			t.Errorf("fitSignature(%q, %d)\n got %q\nwant %q", c.in, c.limit, got, c.want)
		}
	}
}

func TestFieldKeepsThreeFields(t *testing.T) {
	if got := field(`"Fri, Dec 12 · 10:30 AM".`); got != `"Fri, Dec 12 - 10:30 AM".` {
		t.Errorf("got %q", got)
	}
}

func TestFirstSentence(t *testing.T) {
	for doc, want := range map[string]string{
		"Adds numbers. Then more.":                              "Adds numbers.",
		"Formats money, e.g. $1.50. Rounds.":                    "Formats money, e.g. $1.50.",
		"Handles tabs, i.e. the \\t rune. More.":                "Handles tabs, i.e. the \\t rune.",
		"Strips commas, etc. from text. More.":                  "Strips commas, etc. from text.",
		"Strips commas, etc. Returns text.":                     "Strips commas, etc.",
		"Compares a vs. b. More.":                               "Compares a vs. b.",
		"Formats U.S. phone numbers. More.":                     "Formats U.S. phone numbers.",
		"Returns `x.` More.":                                    "Returns `x.`",
		"Is this staff (or admin?) More.":                       "Is this staff (or admin?)",
		"Reads a file.txt from disk":                            "Reads a file.txt from disk",
		"No full stop\n\nSecond paragraph.":                     "No full stop",
		"Wraps over\n  two lines. More.":                        "Wraps over two lines.",
		"-----\nHelpers for text\n-----\nMore":                  "Helpers for text",
		"PROJ-123: Fixes the thing.":                            "Fixes the thing.",
		"(PROJ-123) - Fixes the thing.":                         "Fixes the thing.",
		"PROJ-123":                                              "",
		"UTF-8 text decoder.":                                   "UTF-8 text decoder.",
		"SHA-256 of a file.":                                    "SHA-256 of a file.",
		"PROJ-123 - Fixes it.":                                  "Fixes it.",
		"Keeps updated_at current (PROJ-1234). Same as touch.":  "Keeps updated_at current.",
		"Uploader (PROJ-599), with previews.":                   "Uploader, with previews.",
		"Fixes it (PROJ-1, PROJ-2) quickly.":                    "Fixes it quickly.",
		"Encodes text (UTF-8). More.":                           "Encodes text (UTF-8).",
		"Hashes it (SHA-256).":                                  "Hashes it (SHA-256).",
		"The ``??`` operator: ``default`` when ``None``. More.": "The ``??`` operator: ``default`` when ``None``.",
		"Requires an `@` and a `.` in it. More.":                "Requires an `@` and a `.` in it.",
		"Unclosed ` tick. More.":                                "Unclosed ` tick.",
		"Safe editor extensions\nExported under both names":     "Safe editor extensions",
		"Checks for a new session\nA session is:\n- a new day":  "Checks for a new session",
		"Lists rules:\n- one. Two.":                             "Lists rules:",
		"PROJ-12\nLoads the page":                               "Loads the page",
		"A spinner and \"Loading...\" over the page. More.":     "A spinner and \"Loading...\" over the page.",
		"Waits... Then retries.":                                "Waits...",
		"Calls toast() and useToast(). More.":                   "Calls toast() and useToast().",
		"Keeps a copy in sessionStorage.\nShows a spinner.":     "Keeps a copy in sessionStorage.",
		"-----": "",
		"":      "",
	} {
		if got := firstSentence(doc, nil); got != want {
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

func TestDescribe(t *testing.T) {
	long := "Loads every saved goal for the signed-in user, newest first, from local state."
	for _, c := range []struct {
		doc   string
		limit int
		want  string
	}{
		{"Adds numbers.", 220, "Adds numbers."},
		{"", 220, undocumented},
		{"Deprecated: Use Add.", 220, "DEPRECATED: Use Add."},
		{"Adds numbers.\n\n@deprecated", 220, "Adds numbers. DEPRECATED"},
		{"Adds numbers.\n\n@deprecated Use Sum\nfrom math.", 220, "Adds numbers. DEPRECATED: Use Sum from math."},
		{"Converts it.\n\n.. deprecated:: 2.1\n   Use other().", 220, "Converts it. DEPRECATED: Use other()."},
		{long + "\n@deprecated Use useGoals.", 60, "Loads every saved goal for the si… DEPRECATED: Use useGoals."},
	} {
		if got := describe(c.doc, nil, c.limit); got != c.want {
			t.Errorf("describe(%q, %d) = %q, want %q", c.doc, c.limit, got, c.want)
		}
	}
}
