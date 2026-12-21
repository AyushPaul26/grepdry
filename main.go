// Command grepdry writes a greppable index of the code in a repo, so that coding agents
// find existing code before they write it again.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/rifflock/grepdry/internal/index"
	"github.com/rifflock/grepdry/internal/templates"
)

const usage = `grepdry writes a greppable index of the code in a repo.

Usage: grepdry [-C dir] <command>

Commands:
  init              detect languages, write grepdry.json and build the index
  generate          rebuild the index
  check             fail if the index is out of date or undocumented code was added
  snippet <name>    print text to paste into your repo:
                      agents   instructions for CLAUDE.md, AGENTS.md and similar
                      review   instructions for a pull-request review agent
                      ci       a GitHub Actions workflow
  version           print the version

Exit codes: 0 success, 1 check failed, 2 error.
`

// version is set by release builds.
var version = ""

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run executes a command line and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("grepdry", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	dir := flags.String("C", "", "run as if started in this directory")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "grepdry:", err)
		return 2
	}

	command, rest := flags.Arg(0), []string{}
	if flags.NArg() > 1 {
		rest = flags.Args()[1:]
	}
	if want := map[string]int{"snippet": 1}[command]; command != "" && command != "help" && len(rest) != want {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch command {
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintln(stdout, currentVersion())
		return 0
	case "init", "generate", "check", "snippet":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	root, err := findRoot(*dir)
	if err != nil {
		return fail(err)
	}
	if command == "snippet" {
		c, err := index.LoadConfig(root)
		if err != nil {
			return fail(err)
		}
		v := templates.Vars{OutDir: c.OutDir, Regenerate: c.RegenerateCommand, Version: "latest"}
		// A local build ("v0.0.0-…+dirty") can't be installed, so it keeps @latest.
		if ver := currentVersion(); strings.HasPrefix(ver, "v") && !strings.Contains(ver, "+") {
			v.Version = ver
		}
		for _, a := range c.Areas {
			about := a.Description
			if about == "" {
				about = a.Name
			}
			file := path.Join(c.OutDir, a.Name+".txt")
			v.Index = append(v.Index, templates.IndexFile{Path: file, About: about, Lang: a.Lang,
				Components: len(a.Kinds) == 1 && a.Kinds[0] == "component", Entries: countEntries(filepath.Join(root, file))})
		}
		text, ok := templates.Render(rest[0], v)
		if !ok {
			return fail(fmt.Errorf("unknown snippet %q (use agents, review or ci)", rest[0]))
		}
		fmt.Fprint(stdout, text)
		return 0
	}
	if command == "init" {
		if err := index.WriteConfig(root); errors.Is(err, os.ErrExist) {
			return fail(fmt.Errorf("%s already exists; run `grepdry generate`", index.ConfigName))
		} else if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "Wrote", index.ConfigName)
	}
	c, err := index.LoadConfig(root)
	if err != nil {
		return fail(err)
	}
	result, err := index.Build(root, c, command == "init")
	if err != nil {
		if command == "init" {
			fmt.Fprintf(stderr, "grepdry: %v\n\n%s was written, but the index was not. Fix the problem above, then run `grepdry generate`.\n", err, index.ConfigName)
			return 2
		}
		return fail(err)
	}
	if command == "init" {
		for _, rt := range result.Runtimes {
			fmt.Fprintln(stdout, "Using "+rt)
		}
		var limits []string
		for _, a := range c.Areas {
			if n, ok := result.Ratchet[a.Name]; ok {
				limits = append(limits, fmt.Sprintf("%s %d", a.Name, n))
			}
		}
		if len(limits) > 0 {
			fmt.Fprintf(stdout, "Undocumented entries: %s. These are now the limits; new code must not add to them.\n", strings.Join(limits, ", "))
		}
	}
	for _, w := range result.Warnings {
		fmt.Fprintln(stderr, "warning: "+w)
	}
	if command == "check" {
		return check(result, stdout)
	}
	if err := result.Write(); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Indexed %d entries in %s (%d files changed)\n", result.Entries, c.OutDir, len(result.Stale))
	for _, g := range result.Growth {
		fmt.Fprintln(stderr, "warning: "+growthMessage(g))
		for i, line := range g.New {
			if i == 10 {
				fmt.Fprintf(stderr, "  … and %d more\n", len(g.New)-i)
				break
			}
			fmt.Fprintln(stderr, "  "+line)
		}
	}
	if command == "init" {
		if len(result.Folders) > 1 {
			fmt.Fprintln(stdout, "\nMost entries come from:")
			for i, f := range result.Folders {
				if i == 8 {
					break
				}
				fmt.Fprintf(stdout, "  %6d  %s\n", f.Entries, f.Path)
			}
			fmt.Fprintln(stdout, "If any of these hold tests, scripts or generated code, add them to an area's \"exclude\".")
		}
		fmt.Fprint(stdout, "\nNext:\n"+
			"  1. Review the areas in grepdry.json.\n"+
			"  2. grepdry snippet agents >> AGENTS.md   (or CLAUDE.md)\n"+
			"  3. grepdry snippet ci > .github/workflows/code-index.yml\n"+
			"  4. Commit the result.\n")
	}
	return 0
}

// check reports every problem with the committed index and returns the exit code.
func check(r *index.Result, w io.Writer) int {
	if len(r.Stale) == 0 && len(r.Growth) == 0 {
		fmt.Fprintf(w, "The code index is current (%d entries)\n", r.Entries)
		return 0
	}
	prefix := "error: "
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		prefix = "::error::"
	}
	for _, s := range r.Stale {
		fmt.Fprintln(w, s.File)
		for _, line := range s.Diff {
			fmt.Fprintln(w, "  "+line)
		}
	}
	if len(r.Stale) > 0 {
		fmt.Fprintf(w, "%sThe code index is out of date. Run `%s` and commit the result.\n", prefix, r.Config.RegenerateCommand)
	}
	for _, g := range r.Growth {
		fmt.Fprintln(w, prefix+growthMessage(g))
	}
	return 1
}

// growthMessage explains a ratchet failure and how to fix it.
func growthMessage(g index.Growth) string {
	return fmt.Sprintf("%s has %d undocumented entries, up from %d. Give the new code a doc comment whose first sentence says what it does; that sentence is how the next author finds it.",
		g.File, g.Count, g.Ceiling)
}

// findRoot returns the nearest directory with a grepdry.json, else the top of the git
// repo, else the directory itself.
func findRoot(dir string) (string, error) {
	start, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(start); err != nil {
		return "", err
	} else if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", start)
	}
	top := start
	if out, err := exec.Command("git", "-C", start, "rev-parse", "--show-cdup").Output(); err == nil {
		top = filepath.Join(start, strings.TrimSpace(string(out)))
	}
	for d := start; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, index.ConfigName)); err == nil {
			return d, nil
		}
		if d == top || d == filepath.Dir(d) {
			return top, nil
		}
	}
}

// countEntries returns the number of entries in an index file, or 0 if it can't be read.
func countEntries(file string) int {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			n++
		}
	}
	return n
}

// currentVersion returns the release version, or the module version of a go install.
func currentVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}
