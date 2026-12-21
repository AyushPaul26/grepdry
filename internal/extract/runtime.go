package extract

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// A requirement is the runtime version a project declares, such as requires-python
// in pyproject.toml or the version in .nvmrc.
type requirement struct {
	spec   string // as written
	source string // the file it came from, slash-separated relative to the repo root
	c      constraint
}

// An interp is the interpreter picked to run an extractor script.
type interp struct {
	name    string // Python or Node
	path    string
	version version
	why     string // how it was picked, for messages
}

// String describes the interpreter and why it was picked, for messages.
func (r *interp) String() string {
	return r.label() + ", " + r.why
}

// label names the interpreter without the reason it was picked.
func (r *interp) label() string {
	return fmt.Sprintf("%s %s (%s)", r.name, r.version, r.path)
}

// A toolchain says how to find the interpreter one language's extractor needs.
type toolchain struct {
	name     string  // Python or Node
	envVar   string  // overrides the search
	min      version // the oldest release the extractor script runs on
	commands []string
	installs func() []string // globs of interpreters installed by version managers
	searched string          // where the search looks, for messages
	probe    []string        // arguments that print the version and executable path
	// spec reads the version a folder declares, or returns nil.
	spec func(root, dir string) *requirement
	// venv returns the interpreter of a virtual environment in a folder, or "".
	venv func(dir string) string
	// anyVersion is set when the version does not change how files parse, so a
	// mismatch warns instead of failing.
	anyVersion bool
	install    func(v version) string // install advice
}

// A candidate is an installed interpreter and the version it reported.
type candidate struct {
	path    string
	version version
}

// resolver picks a runtime for each folder of a repo, reading what the folder and
// those above it declare. It caches what it learns for one run.
type resolver struct {
	tc    *toolchain
	root  string
	dirs  map[string]*folder
	picks map[string]*pick

	once  sync.Once
	found []candidate
}

// folder holds what a folder and its parents declare.
type folder struct {
	req  *requirement
	venv string // absolute path of the interpreter
}

// pick is the cached outcome of choosing a runtime for one declaration.
type pick struct {
	rt      *interp
	warning string
	err     error
}

// newResolver starts a resolver for one toolchain and one run over the repo at root.
func newResolver(tc *toolchain, root string) *resolver {
	return &resolver{tc: tc, root: root, dirs: map[string]*folder{}, picks: map[string]*pick{}}
}

// folder returns what dir, slash-separated relative to the root, and its parents
// declare. The nearest declaration wins.
func (r *resolver) folder(dir string) *folder {
	if f, ok := r.dirs[dir]; ok {
		return f
	}
	f := &folder{}
	if r.tc.spec != nil {
		f.req = r.tc.spec(r.root, dir)
	}
	if r.tc.venv != nil {
		f.venv = r.tc.venv(filepath.Join(r.root, filepath.FromSlash(dir)))
	}
	if dir != "." && (f.req == nil || (r.tc.venv != nil && f.venv == "")) {
		parent := r.folder(path.Dir(dir))
		if f.req == nil {
			f.req = parent.req
		}
		if f.venv == "" {
			f.venv = parent.venv
		}
	}
	r.dirs[dir] = f
	return f
}

// runtimeFor picks the runtime for files in dir. The warning, if any, explains a
// fallback from the version the project asks for.
func (r *resolver) runtimeFor(dir string) (*interp, string, error) {
	f := r.folder(dir)
	key := f.venv
	if f.req != nil {
		key += "\x00" + f.req.source
	}
	p, ok := r.picks[key]
	if !ok {
		p = &pick{}
		p.rt, p.warning, p.err = r.choose(f)
		r.picks[key] = p
	}
	return p.rt, p.warning, p.err
}

// choose picks the interpreter for what a folder declares: the override, then its
// virtual environment, then an installed version that fits, then a newer one.
func (r *resolver) choose(f *folder) (*interp, string, error) {
	tc, req := r.tc, f.req
	if name := os.Getenv(tc.envVar); name != "" {
		exe, err := exec.LookPath(name)
		if err != nil {
			return nil, "", fmt.Errorf("%s is set to %q, which was not found", tc.envVar, name)
		}
		c, err := r.probe(exe)
		if err != nil {
			return nil, "", fmt.Errorf("%s is set to %q, which did not run: %v", tc.envVar, name, err)
		}
		rt := &interp{name: tc.name, path: exe, version: c.version, why: "set by " + tc.envVar}
		if req != nil && !tc.anyVersion && !req.c.newEnough(c.version) {
			return rt, fmt.Sprintf("%s is %s %s, older than the %s that %s asks for", tc.envVar, tc.name, c.version, req.spec, req.source), nil
		}
		return rt, "", nil
	}

	var notes []string
	if f.venv != "" {
		rel := r.rel(f.venv)
		c, err := r.probe(f.venv)
		switch {
		case err != nil:
			notes = append(notes, fmt.Sprintf("%s did not run: %v", rel, err))
		case c.version.cmp(tc.min) < 0:
			notes = append(notes, fmt.Sprintf("%s is %s %s, too old for grepdry", rel, tc.name, c.version))
		case req != nil && !req.c.newEnough(c.version):
			notes = append(notes, fmt.Sprintf("%s is %s %s, older than %s asks for", rel, tc.name, c.version, req.source))
		default:
			return &interp{name: tc.name, path: f.venv, version: c.version, why: "the project's virtual environment"}, "", nil
		}
	}

	found := r.candidates()
	var matching, newer, usable []candidate
	for _, c := range found {
		if c.version.cmp(tc.min) < 0 {
			continue
		}
		usable = append(usable, c)
		if req == nil || req.c.allows(c.version) {
			matching = append(matching, c)
		} else if req.c.newEnough(c.version) {
			newer = append(newer, c)
		}
	}
	if len(matching) > 0 {
		c := matching[0]
		why := fmt.Sprintf("the newest %s found; the project does not say which version it uses", tc.name)
		if req != nil {
			why = fmt.Sprintf("%s asks for %s", req.source, req.spec)
		}
		return &interp{name: tc.name, path: c.path, version: c.version, why: why}, "", nil
	}
	if tc.anyVersion && len(usable) > 0 {
		newer = usable
	}
	if len(newer) > 0 {
		c := newer[0]
		rt := &interp{name: tc.name, path: c.path, version: c.version,
			why: fmt.Sprintf("the closest to the %s that %s asks for", req.spec, req.source)}
		reason := fmt.Sprintf("which reads code written for %s", req.spec)
		if tc.anyVersion {
			reason = "the version does not change how grepdry reads the code"
		}
		return rt, fmt.Sprintf("%s asks for %s %s, which is not installed; using %s %s (%s) instead, %s",
			req.source, tc.name, req.spec, tc.name, c.version, c.path, reason), nil
	}
	return nil, "", r.report(req, found, notes)
}

// report explains in full why no runtime fits, and how to fix it.
func (r *resolver) report(req *requirement, found []candidate, notes []string) error {
	tc := r.tc
	var b strings.Builder
	need := tc.min
	if req != nil {
		fmt.Fprintf(&b, "%s asks for %s %s, and no installed %s can read the code.\n", req.source, tc.name, req.spec, tc.name)
		if low := req.c.lowest(); low.newer(need) {
			need = low
		}
	} else {
		fmt.Fprintf(&b, "grepdry needs %s %s or newer, and none was found.\n", tc.name, tc.min)
	}
	if len(found) == 0 {
		fmt.Fprintf(&b, "  Found no %s installed.\n", tc.name)
	} else {
		b.WriteString("  Found:\n")
		for _, c := range found {
			fmt.Fprintf(&b, "    %-9s %s\n", c.version, c.path)
		}
	}
	for _, n := range notes {
		fmt.Fprintf(&b, "  %s.\n", n)
	}
	fmt.Fprintf(&b, "  Searched %s.\n", tc.searched)
	b.WriteString("  To fix it, do one of these:\n")
	fmt.Fprintf(&b, "    - %s\n", tc.install(need))
	if tc.venv != nil {
		dir := "the project folder"
		if req != nil {
			dir = path.Join(path.Dir(req.source), ".venv")
		}
		fmt.Fprintf(&b, "    - create a virtual environment at %s with a %s that fits\n", dir, tc.name)
	}
	fmt.Fprintf(&b, "    - set %s to the %s to use", tc.envVar, tc.name)
	return fmt.Errorf("%s", b.String())
}

// candidates returns every interpreter found on PATH or in a version manager, newest
// first. Each is run once to learn its version.
func (r *resolver) candidates() []candidate {
	r.once.Do(func() {
		var paths []string
		for _, c := range r.tc.commands {
			if p, err := exec.LookPath(c); err == nil {
				paths = append(paths, p)
			}
		}
		for _, pattern := range r.tc.installs() {
			matches, _ := filepath.Glob(pattern)
			paths = append(paths, matches...)
		}
		seen := map[string]bool{}
		var unique []string
		for _, p := range paths {
			real, err := filepath.EvalSymlinks(p)
			if err != nil {
				continue
			}
			if !seen[real] {
				seen[real] = true
				unique = append(unique, p)
			}
		}
		results := make([]*candidate, len(unique))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		for i, p := range unique {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if c, err := r.probe(p); err == nil {
					results[i] = &c
				}
			}()
		}
		wg.Wait()
		seen = map[string]bool{}
		for _, c := range results {
			if c == nil {
				continue
			}
			real, err := filepath.EvalSymlinks(c.path)
			if err != nil {
				real = c.path
			}
			if !seen[real] {
				seen[real] = true
				r.found = append(r.found, *c)
			}
		}
		sort.SliceStable(r.found, func(i, j int) bool { return r.found[i].version.newer(r.found[j].version) })
	})
	return r.found
}

// probe runs an interpreter to learn its version and the real executable behind it,
// which resolves version-manager shims.
func (r *resolver) probe(exe string) (candidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, r.tc.probe...)
	cmd.Dir = r.root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return candidate{}, fmt.Errorf("%s", firstLineOf(msg))
		}
		return candidate{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	v, ok := parseVersion(lines[0])
	if !ok || len(lines) < 2 {
		return candidate{}, fmt.Errorf("unexpected version output %q", out)
	}
	real := strings.TrimSpace(lines[1])
	if real == "" {
		real = exe
	}
	return candidate{path: real, version: v}, nil
}

// rel shows a path relative to the repo root when it is inside it.
func (r *resolver) rel(p string) string {
	if rel, err := filepath.Rel(r.root, p); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return p
}

// pin makes a constraint from a version a tool pins, such as "3.12.4" in
// .python-version. Only the first parts count: every 3.12 parses the same code.
func pin(spec, source string, parts int) *requirement {
	v, ok := parseVersion(spec)
	if !ok {
		return nil
	}
	return &requirement{spec: v[:min(parts, len(v))].String(), source: source, c: constraint{{{"=", v[:min(parts, len(v))]}}}}
}

// rangeReq makes a requirement from a range such as ">=3.12,<4".
func rangeReq(spec, source string) *requirement {
	c, ok := parseConstraint(spec)
	if !ok {
		return nil
	}
	return &requirement{spec: spec, source: source, c: c}
}

// readText returns a file's text, or "" when it cannot be read.
func readText(root, dir, name string) string {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), name))
	if err != nil {
		return ""
	}
	return string(raw)
}

// firstLineOf returns the first line that is not blank or a comment.
func firstLineOf(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// toolVersions reads a tool's version from an asdf .tool-versions file.
func toolVersions(text string, tools ...string) string {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			for _, t := range tools {
				if fields[0] == t {
					return fields[1]
				}
			}
		}
	}
	return ""
}

var tomlKey = regexp.MustCompile(`^\s*("?)([\w.-]+)("?)\s*=\s*(?:\[\s*)?["']([^"']*)["']`)

// tomlValue reads a string value from a TOML table, or the first string of an array
// value. It reads only the simple forms that version settings use.
func tomlValue(text, table, key string) string {
	current := ""
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			current = strings.Trim(trimmed, "[] \t")
			continue
		}
		if current != table {
			continue
		}
		if m := tomlKey.FindStringSubmatch(line); m != nil && m[2] == key {
			return m[4]
		}
	}
	return ""
}

// home returns the user's home folder, or "" when it is unknown.
func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// envOr returns the environment variable, or def when it is unset.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// dataHome is the XDG data folder that uv, fnm and mise install into.
func dataHome() string {
	return envOr("XDG_DATA_HOME", filepath.Join(home(), ".local", "share"))
}

// brewPrefixes are where Homebrew may be installed.
func brewPrefixes() []string {
	if p := os.Getenv("HOMEBREW_PREFIX"); p != "" {
		return []string{p}
	}
	return []string{"/opt/homebrew", "/usr/local"}
}
