package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

const indexDir = "docs/code-index"

// grepdry runs a command in dir and returns its exit code and combined output.
func grepdry(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(append([]string{"-C", dir}, args...), &out, &out)
	return code, out.String()
}

// mustRun runs a command and fails the test unless it exits with the wanted code.
func mustRun(t *testing.T, want int, dir string, args ...string) string {
	t.Helper()
	code, out := grepdry(t, dir, args...)
	if code != want {
		t.Fatalf("grepdry %v: exit %d, want %d\n%s", args, code, want, out)
	}
	return out
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func contains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestGolden(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/polyglot")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, 0, dir, "init")
	got := map[string]string{"grepdry.json": read(t, dir, "grepdry.json")}
	files, err := os.ReadDir(filepath.Join(dir, indexDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		got[f.Name()] = read(t, dir, indexDir+"/"+f.Name())
	}
	if *update {
		if err := os.RemoveAll("testdata/golden"); err != nil {
			t.Fatal(err)
		}
		for name, text := range got {
			write(t, "testdata/golden", name, text)
		}
	}
	golden, err := os.ReadDir("testdata/golden")
	if err != nil {
		t.Fatal(err)
	}
	if len(golden) != len(got) {
		t.Errorf("wrote %d files, want %d", len(got), len(golden))
	}
	for _, f := range golden {
		if want := read(t, "testdata/golden", f.Name()); got[f.Name()] != want {
			t.Errorf("%s differs (go test -update rewrites it)\ngot:\n%s\nwant:\n%s", f.Name(), got[f.Name()], want)
		}
	}
	contains(t, mustRun(t, 0, dir, "generate"), "(0 files changed)")
	mustRun(t, 0, dir, "check")
}

func TestCheckFindsStaleFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "a.go", "package a\n\n// Adds numbers.\nfunc Add() {}\n")
	write(t, dir, "f.sql", "-- Says hello.\nCREATE FUNCTION hello() RETURNS text AS $$ $$;\n")
	mustRun(t, 1, dir, "check") // nothing generated yet
	mustRun(t, 0, dir, "generate")
	mustRun(t, 0, dir, "check")

	// An edit that moves code without changing it leaves the index alone.
	write(t, dir, "a.go", "package a\n\nvar x = 1\n\n// Adds numbers.\nfunc Add() {}\n")
	mustRun(t, 0, dir, "check")

	write(t, dir, "a.go", "package a\n\n// Sums numbers.\nfunc Add() {}\n")
	before := read(t, dir, indexDir+"/go.txt")
	out := mustRun(t, 1, dir, "check")
	contains(t, out, "- a.go · Add() · Adds numbers.", "+ a.go · Add() · Sums numbers.", "grepdry generate")
	if strings.Contains(out, "sql.txt") {
		t.Errorf("reported a current file as stale:\n%s", out)
	}
	if read(t, dir, indexDir+"/go.txt") != before {
		t.Error("check changed the index")
	}
}

func TestCheckCapsTheDiff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package a\n"
	for c := 'A'; c <= 'Z'; c++ {
		src += "\n// Does " + string(c) + ".\nfunc " + string(c) + "() {}\n\n// Does it twice.\nfunc " + string(c) + "2() {}\n"
	}
	write(t, dir, "a.go", src)
	contains(t, mustRun(t, 1, dir, "check"), "more lines")
}

func TestRatchet(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ceiling := func(want string) {
		t.Helper()
		contains(t, read(t, dir, indexDir+"/ratchet.json"), `"go": `+want+"\n")
	}
	write(t, dir, "a.go", "package a\n\nfunc A() {}\n\nfunc B() {}\n")
	mustRun(t, 0, dir, "generate")
	ceiling("2")

	write(t, dir, "a.go", "package a\n\n// Does A.\nfunc A() {}\n\nfunc B() {}\n")
	mustRun(t, 0, dir, "generate")
	ceiling("1")

	write(t, dir, "b.go", "package a\n\nfunc C() {}\n")
	contains(t, mustRun(t, 0, dir, "generate"), "warning:", "b.go · C() · (undocumented)")
	ceiling("1")
	contains(t, mustRun(t, 1, dir, "check"), "2 undocumented entries, up from 1")

	write(t, dir, "b.go", "package a\n\n// Does C.\nfunc C() {}\n")
	mustRun(t, 0, dir, "generate")
	mustRun(t, 0, dir, "check")
}

// A fresh init sets the ceilings from today's counts, whatever an older
// ratchet.json held, since its areas may have changed.
func TestInitStartsTheRatchetAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "a.go", "package a\n\nfunc A() {}\n\nfunc B() {}\n")
	write(t, dir, indexDir+"/ratchet.json", `{"go": 0}`+"\n")
	out := mustRun(t, 0, dir, "init")
	contains(t, out, "Undocumented entries: go 2.")
	if strings.Contains(out, "warning:") {
		t.Errorf("init compared against the old ratchet:\n%s", out)
	}
	contains(t, read(t, dir, indexDir+"/ratchet.json"), `"go": 2`+"\n")
	mustRun(t, 0, dir, "check")
}

func TestRatchetCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "grepdry.json", `{"areas": [{"name": "go", "lang": "go", "ratchet": false}]}`)
	write(t, dir, "a.go", "package a\n")
	mustRun(t, 0, dir, "generate")
	write(t, dir, "a.go", "package a\n\nfunc A() {}\n")
	mustRun(t, 0, dir, "generate")
	mustRun(t, 0, dir, "check")
}

func TestRenamedAreaRemovesItsOldFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "a.go", "package a\n")
	write(t, dir, indexDir+"/notes.txt", "written by a person\n")
	mustRun(t, 0, dir, "init")
	write(t, dir, "grepdry.json", `{"areas": [{"name": "backend", "lang": "go"}]}`)
	mustRun(t, 1, dir, "check")
	mustRun(t, 0, dir, "generate")
	if _, err := os.Stat(filepath.Join(dir, indexDir, "go.txt")); !os.IsNotExist(err) {
		t.Error("go.txt was not removed")
	}
	read(t, dir, indexDir+"/notes.txt") // files grepdry did not write are kept
}

func TestAreasSplitByDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "grepdry.json", `{"areas": [
		{"name": "api", "lang": "go", "root": "api", "exclude": ["**/gen/**", "*.gen.go"]},
		{"name": "cli", "lang": "go", "root": "cli"}]}`)
	write(t, dir, "api/a.go", "package a\n\nfunc InAPI() {}\n")
	write(t, dir, "api/gen/b.go", "package a\n\nfunc Excluded() {}\n")
	write(t, dir, "api/c.gen.go", "package a\n\nfunc Excluded() {}\n")
	write(t, dir, "cli/a.go", "package a\n\nfunc InCLI() {}\n")
	write(t, dir, "apiary/a.go", "package a\n\nfunc Elsewhere() {}\n")
	contains(t, mustRun(t, 0, dir, "generate"), "Indexed 2 entries")
	contains(t, read(t, dir, indexDir+"/api.txt"), "InAPI")
	contains(t, read(t, dir, indexDir+"/cli.txt"), "InCLI")
}

func TestGitRepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	write(t, dir, ".gitignore", "ignored/\n")
	write(t, dir, "ignored/a.go", "package a\n\nfunc Ignored() {}\n")
	write(t, dir, "sub/dir/a.go", "package a\n\nfunc Found() {}\n")
	contains(t, mustRun(t, 0, filepath.Join(dir, "sub", "dir"), "generate"), "Indexed 1 entries")
	contains(t, read(t, dir, indexDir+"/go.txt"), "sub/dir/a.go · Found()")
}

// realRuntime returns the path of an interpreter on the test's PATH.
func realRuntime(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Skipf("%s is not installed: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// isolate hides every interpreter on this machine from grepdry: PATH, the home
// folder and the version managers' folders all point into empty temporary folders.
// It returns the new PATH folder and home folder.
func isolate(t *testing.T) (bin, home string) {
	t.Helper()
	bin, home = t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, v := range []string{"GREPDRY_PYTHON", "GREPDRY_NODE", "PYENV_ROOT", "UV_PYTHON_INSTALL_DIR",
		"ASDF_DATA_DIR", "MISE_DATA_DIR", "NVM_DIR", "FNM_DIR", "VOLTA_HOME", "XDG_DATA_HOME"} {
		t.Setenv(v, "")
	}
	t.Setenv("N_PREFIX", t.TempDir())
	t.Setenv("HOMEBREW_PREFIX", t.TempDir())
	return bin, home
}

// fakeRuntime installs a script at file that reports the given version when grepdry
// asks, and otherwise runs the real interpreter.
func fakeRuntime(t *testing.T, file, version, real string) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("fake interpreters are shell scripts")
	}
	write(t, filepath.Dir(file), filepath.Base(file), "#!/bin/sh\n"+
		"case \"$*\" in *GREPDRY_PROBE*) printf '%s\\n%s\\n' "+version+" \"$0\"; exit 0;; esac\n"+
		"exec "+real+" \"$@\"\n")
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatal(err)
	}
}

func realPython(t *testing.T) string {
	return realRuntime(t, "python3", "-c", "import sys; print(sys.executable)")
}

func realNode(t *testing.T) string {
	return realRuntime(t, "node", "-p", "process.execPath")
}

// A Python-only repo must not need Node, and a missing runtime must not leave a
// partial index.
func TestRuntimesAreNeededOnlyWhenUsed(t *testing.T) {
	python := realPython(t)
	bin, _ := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.13.1", python)
	dir := t.TempDir()
	write(t, dir, "a.py", "def a():\n    \"\"\"Does A.\"\"\"\n")
	mustRun(t, 0, dir, "init")
	contains(t, read(t, dir, indexDir+"/python.txt"), "a.py · a() · Does A.")

	mixed := t.TempDir()
	write(t, mixed, "a.py", "def a(): pass\n")
	write(t, mixed, "a.ts", "export function a() {}\n")
	contains(t, mustRun(t, 2, mixed, "generate"),
		"grepdry needs Node 18 or newer, and none was found",
		"Found no Node installed", "nvm install 18", "set GREPDRY_NODE")
	if _, err := os.Stat(filepath.Join(mixed, indexDir)); !os.IsNotExist(err) {
		t.Error("wrote a partial index")
	}
}

// Each project is parsed by the Python it declares, not the first one on PATH.
func TestPythonVersionComesFromTheProject(t *testing.T) {
	python := realPython(t)
	bin, home := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.9.6", python)
	fakeRuntime(t, filepath.Join(bin, "python3.12"), "3.12.8", python)
	fakeRuntime(t, filepath.Join(home, ".pyenv/versions/3.11.4/bin/python3"), "3.11.4", python)

	dir := t.TempDir()
	write(t, dir, "api/pyproject.toml", "[project]\nrequires-python = \">=3.12\"\n")
	write(t, dir, "api/src/a.py", "def a(): pass\n")
	write(t, dir, "jobs/.python-version", "3.11.4\n")
	write(t, dir, "jobs/b.py", "def b(): pass\n")
	write(t, dir, "scripts/c.py", "def c(): pass\n")
	out := mustRun(t, 0, dir, "init")
	contains(t, out,
		"Using Python 3.12.8 ("+filepath.Join(bin, "python3.12")+")\n  api/pyproject.toml asks for >=3.12\n  the newest Python found",
		"Using Python 3.11.4 ("+filepath.Join(home, ".pyenv/versions/3.11.4/bin/python3")+"), jobs/.python-version asks for 3.11")
	contains(t, read(t, dir, indexDir+"/python.txt"), "api/src/a.py · a()", "jobs/b.py · b()", "scripts/c.py · c()")
}

func TestVirtualEnvironmentWins(t *testing.T) {
	python := realPython(t)
	bin, _ := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.12.8", python)
	dir := t.TempDir()
	write(t, dir, ".venv/pyvenv.cfg", "home = /usr\n")
	fakeRuntime(t, filepath.Join(dir, ".venv/bin/python3"), "3.13.2", python)
	write(t, dir, "pyproject.toml", "[project]\nrequires-python = \">=3.11\"\n")
	write(t, dir, "pkg/a.py", "def a(): pass\n")
	contains(t, mustRun(t, 0, dir, "init"), "Using Python 3.13.2 ("+filepath.Join(dir, ".venv/bin/python3")+"), the project's virtual environment")
}

// A newer Python can parse code written for an older one, so it stands in, with a
// warning, when the one asked for is not installed.
func TestNewerPythonStandsIn(t *testing.T) {
	python := realPython(t)
	bin, _ := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.9.6", python)
	fakeRuntime(t, filepath.Join(bin, "python3.13"), "3.13.1", python)
	dir := t.TempDir()
	write(t, dir, ".python-version", "3.11\n")
	write(t, dir, "a.py", "def a(): pass\n")
	contains(t, mustRun(t, 0, dir, "init"),
		"warning: .python-version asks for Python 3.11, which is not installed; using Python 3.13.1",
		"which reads code written for 3.11")
}

// When no installed Python can parse the code, the error says what the project asks
// for, what was found and how to fix it.
func TestNoMatchingPythonReportsEverything(t *testing.T) {
	python := realPython(t)
	bin, _ := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.9.6", python)
	fakeRuntime(t, filepath.Join(bin, "python3.11"), "3.11.7", python)
	dir := t.TempDir()
	write(t, dir, "svc/pyproject.toml", "[project]\nrequires-python = \">=3.12\"\n")
	write(t, dir, "svc/a.py", "match = 1\n")
	out := mustRun(t, 2, dir, "init")
	contains(t, out,
		"svc/pyproject.toml asks for Python >=3.12, and no installed Python can read the code.",
		"3.9.6     "+filepath.Join(bin, "python3"),
		"3.11.7    "+filepath.Join(bin, "python3.11"),
		"Searched PATH, pyenv, uv",
		"install Python 3.12 or newer (for example `uv python install 3.12`",
		"create a virtual environment at svc/.venv",
		"set GREPDRY_PYTHON",
		"grepdry.json was written, but the index was not",
		"run `grepdry generate`")
}

// A syntax error names the interpreter that read the file and why it was picked.
func TestPythonSyntaxErrorNamesTheInterpreter(t *testing.T) {
	python := realPython(t)
	bin, _ := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "python3"), "3.13.1", python)
	dir := t.TempDir()
	write(t, dir, "a.py", "def (:\n")
	contains(t, mustRun(t, 2, dir, "generate"), "a.py", "Parsed with Python 3.13.1", "the newest Python found")
}

// Node comes from the version manager the project uses, even when it is not on PATH.
func TestNodeVersionComesFromTheProject(t *testing.T) {
	node := realNode(t)
	bin, home := isolate(t)
	fakeRuntime(t, filepath.Join(bin, "node"), "22.11.0", node)
	fakeRuntime(t, filepath.Join(home, ".nvm/versions/node/v20.18.1/bin/node"), "20.18.1", node)
	dir := t.TempDir()
	write(t, dir, "web/.nvmrc", "lts/iron\n")
	write(t, dir, "web/a.ts", "/** Does A. */\nexport function a() {}\n")
	write(t, dir, "tools/b.js", "export function b() {}\n")
	out := mustRun(t, 0, dir, "init")
	contains(t, out,
		"Using Node 20.18.1 ("+filepath.Join(home, ".nvm/versions/node/v20.18.1/bin/node")+"), web/.nvmrc asks for 20",
		"Using Node 22.11.0 ("+filepath.Join(bin, "node")+"), the newest Node found")
	contains(t, read(t, dir, indexDir+"/ts-functions.txt"), "web/a.ts · a() · Does A.")

	// The Node version does not change how code parses, so a mismatch only warns.
	write(t, dir, "web/.nvmrc", "24\n")
	contains(t, mustRun(t, 0, dir, "generate"),
		"warning: web/.nvmrc asks for Node 24, which is not installed; using Node 22.11.0",
		"the version does not change how grepdry reads the code")
}

func TestSyntaxErrorsNameTheFile(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{"bad.go": "package a\nfunc {", "bad.py": "def (:\n"} {
		dir := t.TempDir()
		write(t, dir, name, src)
		contains(t, mustRun(t, 2, dir, "generate"), name)
	}
}

// Code in the indexed repo must never run, even when it shadows a standard module.
func TestIndexedPythonNeverRuns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "json.py", "open('ran', 'w')\n\ndef dumps(): pass\n")
	mustRun(t, 0, dir, "generate")
	if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
		t.Error("indexed code was executed")
	}
}

func TestConfigErrors(t *testing.T) {
	t.Parallel()
	for config, want := range map[string]string{
		`{"areas": []}`: "no areas",
		`{"areas": [{"name": "a", "lang": "cobol"}]}`:                           "unknown lang",
		`{"areas": [{"name": "../a", "lang": "go"}]}`:                           "area name",
		`{"areas": [{"name": "a", "lang": "go"}, {"name": "A", "lang": "go"}]}`: "listed twice",
		`{"areas": [{"name": "a", "lang": "go", "kinds": ["widget"]}]}`:         "unknown kind",
		`{"outDir": "../x", "areas": [{"name": "a", "lang": "go"}]}`:            "inside the repo",
		`{"aeras": []}`: "unknown field",
	} {
		dir := t.TempDir()
		write(t, dir, "grepdry.json", config)
		contains(t, mustRun(t, 2, dir, "check"), want)
	}
}

func TestCommandLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustRun(t, 2, dir)
	mustRun(t, 2, dir, "nonsense")
	mustRun(t, 2, dir, "generate", "extra")
	mustRun(t, 0, dir, "help")
	mustRun(t, 2, dir, "init") // nothing to index
	write(t, dir, "a.go", "package a\n")
	mustRun(t, 0, dir, "init")
	contains(t, mustRun(t, 2, dir, "init"), "already exists")
	for _, name := range []string{"agents", "review", "ci"} {
		if out := mustRun(t, 0, dir, "snippet", name); strings.Contains(out, "{{") {
			t.Errorf("%s has an unfilled placeholder", name)
		}
	}
	mustRun(t, 2, dir, "snippet", "other")
}

// The agents snippet's examples search the largest index of functions, not the first
// area's (here SQL, which can't hold a uuid helper), and show the components index.
func TestAgentsSnippetExamples(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "db/schema.sql", "CREATE FUNCTION touch() RETURNS trigger AS $$ BEGIN RETURN NEW; END $$ LANGUAGE plpgsql;\n")
	write(t, dir, "src/ids.ts", "export function isUuid(s: string) { return s; }\nexport function isEmail(s: string) { return s; }\n")
	write(t, dir, "src/dialog.tsx", "export function Dialog() { return <div />; }\n")
	mustRun(t, 0, dir, "init")
	out := mustRun(t, 0, dir, "snippet", "agents")
	contains(t, out, "grep -iE 'valid.*uuid|is.?uuid' docs/code-index/ts-functions.txt")
	contains(t, out, "grep -iE 'dialog|modal|sheet|popover' docs/code-index/ts-components.txt")
	if strings.Contains(out, "' docs/code-index/sql.txt") {
		t.Errorf("an example searches sql.txt:\n%s", out)
	}
}

// A module that asks for a newer Go than grepdry was built with gets a hint, since
// the built-in parser may not know the newer syntax.
func TestGoParseErrorNamesTheGoVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "svc/go.mod", "module x\n\ngo 99.1\n")
	write(t, dir, "svc/a.go", "package a\nfunc {")
	contains(t, mustRun(t, 2, dir, "generate"), "svc/a.go", "svc/go.mod asks for Go 99.1, but this grepdry was built with Go")
}

// Test fixtures are not code anyone reuses, so they stay out of the index.
func TestFixturesAreSkipped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fn := "CREATE FUNCTION %s() RETURNS void AS $$ SELECT 1 $$ LANGUAGE sql;\n"
	write(t, dir, "db/functions/real.sql", fmt.Sprintf(fn, "real_fn"))
	write(t, dir, "svc/tests/fixtures/audit.sql", fmt.Sprintf(fn, "fixture_fn"))
	write(t, dir, "db/testdata/seed.sql", fmt.Sprintf(fn, "testdata_fn"))
	write(t, dir, "api/fixtures/load.py", "def fixture_py(): pass\n")
	write(t, dir, "api/real.py", "def real_py(): pass\n")
	mustRun(t, 0, dir, "init")
	sql, py := read(t, dir, indexDir+"/sql.txt"), read(t, dir, indexDir+"/python.txt")
	contains(t, sql, "real_fn()")
	contains(t, py, "real_py()")
	for _, leaked := range []string{"fixture_fn", "testdata_fn", "fixture_py"} {
		if strings.Contains(sql+py, leaked) {
			t.Errorf("%s was indexed", leaked)
		}
	}
}
