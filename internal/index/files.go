package index

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Directories that never hold a repo's own code.
var commonExcludes = []string{
	"**/node_modules/**", "**/vendor/**", "**/third_party/**", "**/testdata/**",
	"**/.venv/**", "**/venv/**", "**/site-packages/**",
}

// Build output, skipped when there is no .gitignore to say so.
var buildDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true, "target": true,
	".next": true, "__pycache__": true, ".venv": true, "venv": true,
}

// listFiles returns every regular file under root as sorted, slash-separated relative
// paths. In a git repo it leaves out ignored files.
func listFiles(root string) ([]string, error) {
	var files []string
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err == nil {
		seen := map[string]bool{}
		for _, f := range strings.Split(string(out), "\x00") {
			if f == "" || seen[f] {
				continue
			}
			seen[f] = true
			// Skip symlinks, submodules and files deleted but still tracked.
			if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f))); err == nil && info.Mode().IsRegular() {
				files = append(files, f)
			}
		}
	} else {
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && p != root && buildDirs[d.Name()] {
				return filepath.SkipDir
			}
			if d.Type().IsRegular() {
				rel, err := filepath.Rel(root, p)
				if err != nil {
					return err
				}
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

// compileGlobs turns globs into one regexp matching any of them, or nil for none. A
// glob without a slash matches a file name in any directory, as in .gitignore.
func compileGlobs(globs []string) (*regexp.Regexp, error) {
	if len(globs) == 0 {
		return nil, nil
	}
	var parts []string
	for _, g := range globs {
		if !strings.Contains(g, "/") {
			g = "**/" + g
		}
		parts = append(parts, globPattern(strings.TrimPrefix(g, "./")))
	}
	return regexp.Compile("^(?:" + strings.Join(parts, "|") + ")$")
}

// globPattern translates a glob with *, **, ? and {a,b} into regexp syntax.
func globPattern(glob string) string {
	var out strings.Builder
	braces := 0
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			out.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			out.WriteString(".*")
			i++
		case c == '*':
			out.WriteString("[^/]*")
		case c == '?':
			out.WriteString("[^/]")
		case c == '{':
			out.WriteString("(?:")
			braces++
		case c == '}' && braces > 0:
			out.WriteString(")")
			braces--
		case c == ',' && braces > 0:
			out.WriteString("|")
		default:
			out.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return out.String()
}

// hasExtension reports whether a path ends in one of the extensions.
func hasExtension(file string, extensions []string) bool {
	for _, ext := range extensions {
		if path.Ext(file) == ext {
			return true
		}
	}
	return false
}

// under reports whether file is inside dir, where "." is the repo root.
func under(file, dir string) bool {
	dir = path.Clean(dir)
	return dir == "." || strings.HasPrefix(file, dir+"/")
}
