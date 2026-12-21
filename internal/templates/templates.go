// Package templates holds the text that users paste into their own repos.
package templates

import (
	"embed"
	"strings"
)

//go:embed *.md *.yml
var files embed.FS

var names = map[string]string{"agents": "agents.md", "review": "review.md", "ci": "ci.yml"}

// IndexFile is one index file of a repo and what it lists.
type IndexFile struct {
	Path, About string
	Lang        string
	Components  bool // lists only components
	Entries     int  // entries in the file now, or 0 when it hasn't been written
}

// Vars fills in a template for one repo.
type Vars struct {
	OutDir, Regenerate string
	Version            string // the grepdry release to install, or "latest"
	Index              []IndexFile
}

// Render returns a template filled in for a repo, and false for an unknown name.
func Render(name string, v Vars) (string, bool) {
	file, ok := names[name]
	if !ok {
		return "", false
	}
	raw, err := files.ReadFile(file)
	if err != nil {
		return "", false
	}
	var list strings.Builder
	for _, f := range v.Index {
		list.WriteString("- `" + f.Path + "`: " + f.About + "\n")
	}
	return strings.NewReplacer("{{outDir}}", v.OutDir, "{{regenerate}}", v.Regenerate, "{{version}}", v.Version,
		"{{files}}", strings.TrimSuffix(list.String(), "\n"), "{{examples}}", examples(v)).Replace(string(raw)), true
}

// examples returns example searches, run against the file an agent most often needs:
// the largest index of functions, preferring code over SQL. A components index, if
// any, gets an example of its own.
func examples(v Vars) string {
	main := v.OutDir + "/<file>.txt"
	best, components := -1, ""
	for _, f := range v.Index {
		if f.Components {
			if components == "" {
				components = f.Path
			}
			continue
		}
		score := f.Entries * 2
		if f.Lang != "sql" {
			score++ // breaks ties, and wins when nothing has been indexed yet
		}
		if score > best {
			best, main = score, f.Path
		}
	}
	lines := []string{
		"grep -iE 'valid.*uuid|is.?uuid' " + main,
		"grep -iE 'iso.?8601|timestamp' " + main,
		"grep -iE ' · [^·]* · .*(retry|backoff)' " + main + "     # descriptions only",
	}
	if components != "" {
		lines = append(lines, "grep -iE 'dialog|modal|sheet|popover' "+components)
	}
	return "      " + strings.Join(lines, "\n      ")
}
