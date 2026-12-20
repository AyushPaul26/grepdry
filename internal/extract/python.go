package extract

import _ "embed"

//go:embed extract.py
var pythonScript string

// Python extracts top-level functions and classes using the interpreter's own ast
// module. The indexed code is parsed, never imported or run.
func Python(root string, files []string) ([]Entry, error) {
	python, err := findRuntime("GREPDRY_PYTHON", "Python", "python3", "python")
	if err != nil {
		return nil, err
	}
	// -I keeps modules in the indexed repo from shadowing the standard library.
	return runJSONLines(root, files, python, "-I", "-W", "ignore", "-c", pythonScript)
}
