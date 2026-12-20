// Package templates holds the text that users paste into their own repos.
package templates

import (
	"embed"
	"strings"
)

//go:embed *.md *.yml
var files embed.FS

var names = map[string]string{"agents": "agents.md", "review": "review.md", "ci": "ci.yml"}

// Render returns a template filled in for a repo, and false for an unknown name.
func Render(name, outDir, regenerate string) (string, bool) {
	file, ok := names[name]
	if !ok {
		return "", false
	}
	raw, err := files.ReadFile(file)
	if err != nil {
		return "", false
	}
	return strings.NewReplacer("{{outDir}}", outDir, "{{regenerate}}", regenerate).Replace(string(raw)), true
}
