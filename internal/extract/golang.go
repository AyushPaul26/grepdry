package extract

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// Go extracts top-level functions, exported or not. Methods are left out because
// they are found through their type.
func Go(root string, files []string) ([]Entry, error) {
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
