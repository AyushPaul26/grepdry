// Package extract turns source files into index entries, one extractor per language.
package extract

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Entry is one indexable declaration. Subprocess extractors emit it as a JSON line.
type Entry struct {
	Kind string `json:"kind"` // function, hook, component or class
	Path string `json:"path"` // slash-separated, relative to the repo root
	Sig  string `json:"sig"`
	Doc  string `json:"doc"` // raw comment text; line breaks are kept
}

// Output is what an extractor found.
type Output struct {
	Entries  []Entry
	Runtimes []string // the interpreters used and why each was picked
	Warnings []string // fallbacks from the version a project asks for
}

// Func extracts entries from files, given as slash-separated paths relative to root.
type Func func(root string, files []string) (Output, error)

// Language describes how to find and read the source files of one language.
type Language struct {
	Extensions []string
	Exclude    []string // globs for tests, stories and generated files
	Extract    Func
}

// Languages maps a config "lang" value to its extractor.
var Languages = map[string]Language{
	"go": {
		Extensions: []string{".go"},
		Exclude:    []string{"*_test.go", "**/mocks/**", "**/testdata/**"},
		Extract:    Go,
	},
	"python": {
		Extensions: []string{".py"},
		Exclude: []string{
			"test_*.py", "*_test.py", "conftest.py", "**/tests/**",
			"**/migrations/**", "**/alembic/versions/**", "*_pb2.py", "*_pb2_grpc.py",
			"**/test/**", "**/fixtures/**", "**/testdata/**",
		},
		Extract: Python,
	},
	"sql": {
		Extensions: []string{".sql"},
		Exclude:    []string{"**/tests/**", "**/test/**", "**/fixtures/**", "**/testdata/**"},
		Extract:    plain(SQL),
	},
	"ts": {
		Extensions: []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"},
		Exclude: []string{
			"*.d.ts", "*.d.mts", "*.d.cts", "*.min.js", "*.test.*", "*.spec.*", "*.stories.*",
			"**/__tests__/**", "**/__mocks__/**", "**/test/**", "**/tests/**", "**/e2e/**", "**/.storybook/**",
			"*.mock.*", "*-mock.*", "*.stub.*", "*-stub.*",
			"**/fixtures/**", "**/__fixtures__/**", "**/testdata/**",
			// Config files that a tool loads and nothing imports.
			"{next,postcss,tailwind,eslint,prettier,stylelint,commitlint,babel,jest,vite,vitest,playwright,cypress," +
				"webpack,rollup,tsup,astro,svelte,nuxt,drizzle,react-router,lint-staged}.config.{ts,mts,cts,js,mjs,cjs}",
			".{eslintrc,prettierrc,babelrc,stylelintrc}.{js,cjs,mjs}",
			// Generated without a header: Supabase types, GraphQL codegen output.
			"database.types.ts", "**/__generated__/**", "*.generated.{ts,tsx,js}",
		},
		Extract: TypeScript,
	},
}

// plain adapts an extractor that runs in-process and needs no runtime.
func plain(f func(root string, files []string) ([]Entry, error)) Func {
	return func(root string, files []string) (Output, error) {
		entries, err := f(root, files)
		return Output{Entries: entries}, err
	}
}

// A job is a group of files that one runtime extracts.
type job struct {
	rt    *interp
	key   string // jobs with the same key are merged
	files []string
}

// runByProject groups files by the runtime their folder calls for, then extracts each
// group at the same time. plan picks the job for a folder; run extracts one job.
func runByProject(root string, files []string, plan func(dir string) (*job, string, error), run func(*job) ([]Entry, error)) (Output, error) {
	var out Output
	jobs := map[string]*job{}
	seenWarning := map[string]bool{}
	var used []*interp // in the order first used
	reasons := map[string][]string{}
	var errs []error
	seenErr := map[string]bool{}
	for _, f := range files {
		j, warning, err := plan(path.Dir(f))
		if err != nil {
			if !seenErr[err.Error()] {
				seenErr[err.Error()] = true
				errs = append(errs, err)
			}
			continue
		}
		if warning != "" && !seenWarning[warning] {
			seenWarning[warning] = true
			out.Warnings = append(out.Warnings, warning)
		}
		id := j.rt.label()
		if reasons[id] == nil {
			used = append(used, j.rt)
		}
		if !slices.Contains(reasons[id], j.rt.why) {
			reasons[id] = append(reasons[id], j.rt.why)
		}
		if jobs[j.key] == nil {
			jobs[j.key] = j
		}
		jobs[j.key].files = append(jobs[j.key].files, f)
	}
	for _, rt := range used {
		if why := reasons[rt.label()]; len(why) == 1 {
			out.Runtimes = append(out.Runtimes, rt.label()+", "+why[0])
		} else {
			out.Runtimes = append(out.Runtimes, rt.label()+"\n  "+strings.Join(why, "\n  "))
		}
	}
	if len(errs) > 0 {
		return Output{}, errors.Join(errs...)
	}
	var (
		wg sync.WaitGroup
		mu sync.Mutex
	)
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entries, err := run(j)
			mu.Lock()
			defer mu.Unlock()
			out.Entries = append(out.Entries, entries...)
			if err != nil {
				errs = append(errs, err)
			}
		}()
	}
	wg.Wait()
	sort.Strings(out.Runtimes)
	sort.Slice(errs, func(i, k int) bool { return errs[i].Error() < errs[k].Error() })
	return out, errors.Join(errs...)
}

// runJSONLines runs an extractor subprocess, feeding it NUL-separated file names
// on stdin and decoding one Entry per line of its stdout.
func runJSONLines(root string, files []string, command string, args ...string) ([]Entry, error) {
	cmd := exec.Command(command, args...)
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(strings.Join(files, "\x00"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s", msg)
		}
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	var entries []Entry
	scanner := bufio.NewScanner(&stdout)
	scanner.Buffer(nil, 64<<20)
	for scanner.Scan() {
		var e Entry
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s: bad extractor output: %w", command, err)
		}
		entries = append(entries, e)
	}
	return entries, scanner.Err()
}
