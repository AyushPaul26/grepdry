package extract

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Go extracts top-level functions, exported or not. Methods are left out because
// they are found through their type. Go is parsed in-process, by the parser of the Go
// release grepdry was built with.
func Go(root string, files []string) (Output, error) {
	entries, err := parseGo(root, files)
	if err != nil {
		err = fmt.Errorf("%w%s", err, goVersionHint(root, files))
	}
	return Output{Entries: entries}, err
}

// parseGo reads each file with go/parser and collects its top-level functions.
func parseGo(root string, files []string) ([]Entry, error) {
	var entries []Entry
	var errs []error
	for _, path := range files {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ast.IsGenerated(file) {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name == "main" || fn.Name.Name == "init" || fn.Name.Name == "_" {
				continue
			}
			var sig bytes.Buffer
			if err := printer.Fprint(&sig, fset, fn.Type); err != nil {
				errs = append(errs, err)
				continue
			}
			entries = append(entries, Entry{
				Kind: "function",
				Path: path,
				Sig:  fn.Name.Name + strings.TrimPrefix(sig.String(), "func"),
				Doc:  fn.Doc.Text(),
			})
		}
	}
	return entries, errors.Join(errs...)
}

var goDirective = regexp.MustCompile(`(?m)^go\s+(\S+)`)

// goVersionHint explains a parse error when a module asks for a newer Go than grepdry
// was built with, whose parser may not know the newer syntax. It returns "" otherwise.
func goVersionHint(root string, files []string) string {
	built, ok := parseVersion(strings.TrimPrefix(runtime.Version(), "go"))
	if !ok {
		return ""
	}
	checked := map[string]bool{}
	for _, f := range files {
		for dir := path.Dir(f); !checked[dir]; dir = path.Dir(dir) {
			checked[dir] = true
			raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), "go.mod"))
			if err == nil {
				if m := goDirective.FindSubmatch(raw); m != nil {
					if want, ok := parseVersion(string(m[1])); ok && want.newer(built) {
						return fmt.Sprintf("\n%s asks for Go %s, but this grepdry was built with Go %s, whose parser may not know newer syntax. Reinstall grepdry with Go %s or newer (go install github.com/rifflock/grepdry@latest).",
							path.Join(dir, "go.mod"), want, built, want)
					}
				}
				break
			}
			if dir == "." {
				break
			}
		}
	}
	return ""
}
