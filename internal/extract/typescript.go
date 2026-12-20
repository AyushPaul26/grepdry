package extract

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"os"
	"path/filepath"
)

//go:embed extract.cjs
var typescriptScript []byte

// The TypeScript parser, minified. Rebuild it with scripts/update-typescript.sh.
//
//go:embed typescript.cjs.gz
var typescriptParser []byte

// TypeScript extracts exported functions, hooks, components and classes from TS and
// JS files. Files are parsed one at a time without type checking.
func TypeScript(root string, files []string) ([]Entry, error) {
	node, err := findRuntime("GREPDRY_NODE", "TypeScript/JavaScript", "node")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "grepdry-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	zr, err := gzip.NewReader(bytes.NewReader(typescriptParser))
	if err != nil {
		return nil, err
	}
	parser, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	script := filepath.Join(dir, "extract.cjs")
	if err := os.WriteFile(filepath.Join(dir, "typescript.cjs"), parser, 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(script, typescriptScript, 0o600); err != nil {
		return nil, err
	}
	return runJSONLines(root, files, node, script)
}
