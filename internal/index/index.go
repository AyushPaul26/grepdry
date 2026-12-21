// Package index builds, writes and checks the index files.
package index

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/rifflock/grepdry/internal/extract"
)

const (
	marker      = "# grepdry index: "
	ratchetName = "ratchet.json"
	maxDiff     = 40
)

// Growth is an area with more undocumented entries than its ceiling allows.
type Growth struct {
	Area           string
	File           string
	Count, Ceiling int
	New            []string // undocumented lines missing from the index on disk
}

// Folder counts the index entries from one folder, two levels deep.
type Folder struct {
	Path    string
	Entries int
}

// Stale is an index file that does not match the source code.
type Stale struct {
	File string
	Diff []string // lines starting with "+ " or "- "
}

// Result is a freshly built index, compared with the one on disk.
type Result struct {
	Config  *Config
	Entries int
	Growth  []Growth
	Stale   []Stale

	Folders  []Folder       // the folders with the most entries, most first
	Runtimes []string       // the interpreters used, and why each was picked
	Warnings []string       // fallbacks from the runtime version a project asks for
	Ratchet  map[string]int // each ratcheted area's undocumented ceiling after this run

	root  string
	files map[string][]byte // path relative to root -> content, nil to delete
}

// Build indexes the repo in memory and compares it with the files on disk. With
// baseline, the stored undocumented ceilings are ignored and start again from the
// current counts, as on a fresh init.
func Build(root string, c *Config, baseline bool) (*Result, error) {
	entries, runtimes, warnings, err := collect(root, c)
	if err != nil {
		return nil, err
	}
	r := &Result{Config: c, Runtimes: runtimes, Warnings: warnings, root: root, files: map[string][]byte{}}

	ceilings, err := readRatchet(filepath.Join(root, c.OutDir, ratchetName))
	if err != nil {
		return nil, err
	}
	if baseline {
		ceilings = nil
	}
	ratchet := map[string]int{}
	expected := map[string]bool{}
	folders := map[string]int{}
	for i := range c.Areas {
		a := &c.Areas[i]
		file := path.Join(c.OutDir, a.Name+".txt")
		expected[a.Name+".txt"] = true
		lines := render(c, a, entries[a.Lang])
		r.Entries += len(lines)
		for _, l := range lines {
			folders[topFolder(l[:strings.Index(l, separator)])]++
		}
		r.files[file] = []byte(header(c, a) + strings.Join(append(lines, ""), "\n"))

		old, err := readText(filepath.Join(root, file))
		if err != nil {
			return nil, err
		}
		if !a.ratcheted() {
			continue
		}
		var missing []string
		for _, l := range lines {
			if strings.HasSuffix(l, " · "+undocumented) {
				missing = append(missing, l)
			}
		}
		ceiling, known := ceilings[a.Name]
		if !known || len(missing) < ceiling {
			ceiling = len(missing)
		}
		ratchet[a.Name] = ceiling
		if len(missing) > ceiling {
			r.Growth = append(r.Growth, Growth{Area: a.Name, File: file, Count: len(missing), Ceiling: ceiling,
				New: subtract(missing, strings.Split(old, "\n"))})
		}
	}
	for p, n := range folders {
		r.Folders = append(r.Folders, Folder{p, n})
	}
	sort.Slice(r.Folders, func(i, j int) bool {
		if r.Folders[i].Entries != r.Folders[j].Entries {
			return r.Folders[i].Entries > r.Folders[j].Entries
		}
		return r.Folders[i].Path < r.Folders[j].Path
	})
	r.Ratchet = ratchet
	raw, err := json.MarshalIndent(ratchet, "", "  ")
	if err != nil {
		return nil, err
	}
	r.files[path.Join(c.OutDir, ratchetName)] = append(raw, '\n')

	// Index files left behind by areas that were renamed or removed.
	existing, err := os.ReadDir(filepath.Join(root, c.OutDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, f := range existing {
		if expected[f.Name()] || f.IsDir() || path.Ext(f.Name()) != ".txt" {
			continue
		}
		text, err := readText(filepath.Join(root, c.OutDir, f.Name()))
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(text, marker) {
			r.files[path.Join(c.OutDir, f.Name())] = nil
		}
	}
	return r, r.compare()
}

// topFolder returns the first two folders of a file's path, or "." for a file at the
// root.
func topFolder(file string) string {
	parts := strings.Split(file, "/")
	if len(parts) == 1 {
		return "."
	}
	return strings.Join(parts[:min(2, len(parts)-1)], "/")
}

var (
	generatedMark = regexp.MustCompile(`(?i)@generated\b|\bauto-?generated\b|\bcode generated\b`)
	generatedWord = regexp.MustCompile(`(?i)\bgenerated\b`)
	doNotEdit     = regexp.MustCompile(`(?i)\bdo not (?:edit|modify)\b`)
)

// isGenerated reports whether a file says in its first lines that a tool wrote it, as
// "@generated", "Code generated … DO NOT EDIT" or "GENERATED from x - do not edit" do.
// Nobody reuses such code by hand, and its source is indexed instead.
func isGenerated(file string) (bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 1024)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, err
	}
	lines := strings.SplitN(string(buf[:n]), "\n", 6)
	head := strings.Join(lines[:min(5, len(lines))], "\n")
	return generatedMark.MatchString(head) || (generatedWord.MatchString(head) && doNotEdit.MatchString(head)), nil
}

// collect runs the extractor of each configured language, all at the same time.
func collect(root string, c *Config) (map[string][]extract.Entry, []string, []string, error) {
	files, err := listFiles(root)
	if err != nil {
		return nil, nil, nil, err
	}
	byLang := map[string][]string{}
	for _, f := range files {
		for i := range c.Areas {
			if a := &c.Areas[i]; a.covers(f) {
				if generated, err := isGenerated(filepath.Join(root, filepath.FromSlash(f))); err != nil {
					return nil, nil, nil, err
				} else if !generated {
					byLang[a.Lang] = append(byLang[a.Lang], f)
				}
				break
			}
		}
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		entries  = map[string][]extract.Entry{}
		runtimes []string
		warnings []string
		errs     []error
	)
	for lang, files := range byLang {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found, err := extract.Languages[lang].Extract(root, files)
			mu.Lock()
			defer mu.Unlock()
			entries[lang] = found.Entries
			runtimes = append(runtimes, found.Runtimes...)
			warnings = append(warnings, found.Warnings...)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", lang, err))
			}
		}()
	}
	wg.Wait()
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
	sort.Strings(runtimes)
	sort.Strings(warnings)
	return entries, runtimes, warnings, errors.Join(errs...)
}

// render returns an area's index lines, sorted and without duplicates.
func render(c *Config, a *Area, entries []extract.Entry) []string {
	seen := map[string]bool{}
	var lines []string
	for _, e := range entries {
		if !a.covers(e.Path) || !a.wants(e.Kind) {
			continue
		}
		doc := truncate(field(firstSentence(e.Doc, c.ticket)), c.Limits.Doc)
		if doc == "" {
			doc = undocumented
		}
		line := e.Path + separator + fitSignature(field(tidySignature(e.Sig)), c.Limits.Signature) + separator + doc
		if !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	return lines
}

// header returns the comment that opens an index file. It holds no counts or example
// search words, so it never causes merge conflicts or false matches.
func header(c *Config, a *Area) string {
	about := a.Description
	if about == "" {
		about = a.Name
	}
	return marker + collapse(about) + "\n" +
		"# Each line is: path · signature · what it does\n" +
		"# Do not read this file whole. Search it by purpose: grep -iE '<word>|<synonym>' " + path.Join(c.OutDir, a.Name+".txt") + "\n" +
		"# Generated by `" + c.RegenerateCommand + "`. Do not edit.\n"
}

// compare records which files on disk differ from the built ones.
func (r *Result) compare() error {
	for _, name := range r.paths() {
		old, err := readText(filepath.Join(r.root, name))
		if err != nil {
			return err
		}
		want := string(r.files[name])
		if old == want && r.files[name] != nil {
			continue
		}
		oldLines, newLines := strings.Split(old, "\n"), strings.Split(want, "\n")
		var diff []string
		for _, l := range subtract(oldLines, newLines) {
			diff = append(diff, "- "+l)
		}
		for _, l := range subtract(newLines, oldLines) {
			diff = append(diff, "+ "+l)
		}
		if len(diff) > maxDiff {
			diff = append(diff[:maxDiff], fmt.Sprintf("… and %d more lines", len(diff)-maxDiff))
		}
		r.Stale = append(r.Stale, Stale{File: name, Diff: diff})
	}
	return nil
}

// Write saves the index, touching only the files that changed.
func (r *Result) Write() error {
	if err := os.MkdirAll(filepath.Join(r.root, r.Config.OutDir), 0o755); err != nil {
		return err
	}
	for _, s := range r.Stale {
		file := filepath.Join(r.root, s.File)
		if r.files[s.File] == nil {
			if err := os.Remove(file); err != nil {
				return err
			}
		} else if err := os.WriteFile(file, r.files[s.File], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// paths returns the files the result writes or deletes, sorted.
func (r *Result) paths() []string {
	names := make([]string, 0, len(r.files))
	for name := range r.files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// readRatchet reads the undocumented-entry ceilings, or nothing on the first run.
func readRatchet(file string) (map[string]int, error) {
	text, err := readText(file)
	if err != nil || text == "" {
		return nil, err
	}
	var ceilings map[string]int
	if err := json.Unmarshal([]byte(text), &ceilings); err != nil {
		return nil, fmt.Errorf("%s: %w (resolve any merge conflict in it first)", file, err)
	}
	return ceilings, nil
}

// readText reads a file with \n line endings, giving "" when it does not exist.
func readText(file string) (string, error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))), err
}

// subtract returns the lines of a that are not in b, keeping their order.
func subtract(a, b []string) []string {
	drop := make(map[string]bool, len(b))
	for _, l := range b {
		drop[l] = true
	}
	var out []string
	for _, l := range a {
		if !drop[l] {
			out = append(out, l)
		}
	}
	return out
}
