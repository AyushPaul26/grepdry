// Package extract turns source files into index entries, one extractor per language.
package extract

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Entry is one indexable declaration. Subprocess extractors emit it as a JSON line.
type Entry struct {
	Kind string `json:"kind"` // function, hook, component or class
	Path string `json:"path"` // slash-separated, relative to the repo root
	Sig  string `json:"sig"`
	Doc  string `json:"doc"` // raw comment text; line breaks are kept
}

// Func extracts entries from files, given as slash-separated paths relative to root.
type Func func(root string, files []string) ([]Entry, error)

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
		Exclude:    []string{"*_test.go", "**/mocks/**"},
		Extract:    Go,
	},
	"python": {
		Extensions: []string{".py"},
		Exclude: []string{
			"test_*.py", "*_test.py", "conftest.py", "**/tests/**",
			"**/migrations/**", "**/alembic/versions/**", "*_pb2.py", "*_pb2_grpc.py",
		},
		Extract: Python,
	},
	"sql": {
		Extensions: []string{".sql"},
		Extract:    SQL,
	},
	"ts": {
		Extensions: []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"},
		Exclude: []string{
			"*.d.ts", "*.d.mts", "*.d.cts", "*.min.js", "*.test.*", "*.spec.*", "*.stories.*",
			"**/__tests__/**", "**/__mocks__/**",
		},
		Extract: TypeScript,
	},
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

// findRuntime locates an interpreter: the environment override first, then each
// candidate on PATH.
func findRuntime(envVar, language string, candidates ...string) (string, error) {
	if override := os.Getenv(envVar); override != "" {
		return exec.LookPath(override)
	}
	for _, c := range candidates {
		if path, err := exec.LookPath(c); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s is needed to index %s files but was not found on PATH; install it, set %s, or remove the %s areas from grepdry.json",
		candidates[0], language, envVar, language)
}
