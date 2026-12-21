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
}

// Render returns a template filled in for a repo, and false for an unknown name.
func Render(name, outDir, regenerate string, index []IndexFile) (string, bool) {
	file, ok := names[name]
	if !ok {
		return "", false
	}
	raw, err := files.ReadFile(file)
	if err != nil {
		return "", false
	}
	var list strings.Builder
	first := outDir + "/<file>.txt"
	for i, f := range index {
		if i == 0 {
			first = f.Path
		}
		list.WriteString("- `" + f.Path + "`: " + f.About + "\n")
	}
	return strings.NewReplacer("{{outDir}}", outDir, "{{regenerate}}", regenerate,
		"{{files}}", strings.TrimSuffix(list.String(), "\n"), "{{first}}", first).Replace(string(raw)), true
}
