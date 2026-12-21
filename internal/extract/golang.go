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

// Go extracts functions and methods, exported or not, type declarations, and exported
// constants and variables. Go is parsed in-process, by the parser of the Go release
// grepdry was built with.
func Go(root string, files []string) (Output, error) {
	entries, err := parseGo(root, files)
	if err != nil {
		err = fmt.Errorf("%w%s", err, goVersionHint(root, files))
	}
	return Output{Entries: entries}, err
}

// parseGo reads each file with go/parser and collects its top-level declarations.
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
		show := func(node any) string {
			var b bytes.Buffer
			if err := printer.Fprint(&b, fset, node); err != nil {
				errs = append(errs, err)
			}
			return b.String()
		}
		add := func(kind, sig, doc string) {
			entries = append(entries, Entry{Kind: kind, Path: path, Sig: sig, Doc: doc})
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				name := d.Name.Name
				sig := strings.TrimPrefix(show(d.Type), "func")
				if d.Recv == nil {
					if name == "main" || name == "init" || name == "_" {
						continue
					}
					add("function", name+sig, d.Doc.Text())
				} else if len(d.Recv.List) == 1 {
					add("method", "("+show(d.Recv.List[0].Type)+")."+name+sig, d.Doc.Text())
				}
			case *ast.GenDecl:
				goDecl(d, show, add)
			}
		}
	}
	return entries, errors.Join(errs...)
}

// typeParams prints a type parameter list, as in [K comparable, V any]; go/printer
// cannot print a bare *ast.FieldList.
func typeParams(list *ast.FieldList, show func(any) string) string {
	parts := make([]string, 0, len(list.List))
	for _, f := range list.List {
		names := make([]string, len(f.Names))
		for i, n := range f.Names {
			names[i] = n.Name
		}
		parts = append(parts, strings.Join(names, ", ")+" "+show(f.Type))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// goDecl adds the types, and the exported constants and variables, of one type,
// const or var declaration. A spec without its own doc takes the group's.
func goDecl(d *ast.GenDecl, show func(any) string, add func(kind, sig, doc string)) {
	docOf := func(own, trailing *ast.CommentGroup) string {
		for _, c := range []*ast.CommentGroup{own, trailing, d.Doc} {
			if text := c.Text(); text != "" {
				return text
			}
		}
		return ""
	}
	var lastType string // a const without values repeats the type above it, as in iota blocks
	for i, spec := range d.Specs {
		switch sp := spec.(type) {
		case *ast.TypeSpec:
			if sp.Name.Name == "_" {
				continue
			}
			sig := "type " + sp.Name.Name
			if sp.TypeParams != nil {
				sig += typeParams(sp.TypeParams, show)
			}
			if sp.Assign.IsValid() {
				sig += " ="
			}
			switch sp.Type.(type) {
			case *ast.StructType:
				sig += " struct"
			case *ast.InterfaceType:
				sig += " interface"
			default:
				sig += " " + show(sp.Type)
			}
			add("type", sig, docOf(sp.Doc, sp.Comment))
		case *ast.ValueSpec:
			typ, values := "", ""
			if sp.Type != nil {
				typ = " " + show(sp.Type)
			}
			if len(sp.Values) > 0 {
				lastType = typ
			} else if d.Tok == token.CONST && i > 0 {
				typ = lastType
			}
			for j, name := range sp.Names {
				if !name.IsExported() {
					continue
				}
				if j < len(sp.Values) {
					values = " = " + show(sp.Values[j])
				} else if len(sp.Values) == 1 {
					values = " = " + show(sp.Values[0])
				}
				add("constant", d.Tok.String()+" "+name.Name+typ+values, docOf(sp.Doc, sp.Comment))
			}
		}
	}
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
