package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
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

// A Python-only repo must not need Node, and a missing runtime must not leave a
// partial index.
func TestRuntimesAreNeededOnlyWhenUsed(t *testing.T) {
	out, err := exec.Command("python3", "-c", "import sys; print(sys.executable)").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GREPDRY_PYTHON", strings.TrimSpace(string(out)))
	t.Setenv("GREPDRY_NODE", "")
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	write(t, dir, "a.py", "def a():\n    \"\"\"Does A.\"\"\"\n")
	mustRun(t, 0, dir, "init")
	contains(t, read(t, dir, indexDir+"/python.txt"), "a.py · a() · Does A.")

	mixed := t.TempDir()
	write(t, mixed, "a.py", "def a(): pass\n")
	write(t, mixed, "a.ts", "export function a() {}\n")
	contains(t, mustRun(t, 2, mixed, "generate"), "node is needed to index TypeScript/JavaScript files")
	if _, err := os.Stat(filepath.Join(mixed, indexDir)); !os.IsNotExist(err) {
		t.Error("wrote a partial index")
	}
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
		`{"areas": [{"name": "a", "lang": "go", "kinds": ["method"]}]}`:         "unknown kind",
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
