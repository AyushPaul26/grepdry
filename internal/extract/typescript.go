package extract

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
)

//go:embed extract.cjs
var typescriptScript []byte

// The TypeScript parser, minified. Rebuild it with scripts/update-typescript.sh.
//
//go:embed typescript.cjs.gz
var typescriptParser []byte

// TypeScript extracts exported functions, hooks, components and classes from TS and
// JS files. Files are parsed one at a time without type checking, always by the
// bundled parser, so the index does not depend on what node_modules holds. Each
// project's files run on the Node version it declares.
func TypeScript(root string, files []string) (Output, error) {
	r := newResolver(nodeToolchain, root)
	plan := func(dir string) (*job, string, error) {
		rt, warning, err := r.runtimeFor(dir)
		if err != nil {
			return nil, "", err
		}
		return &job{rt: rt, key: rt.path}, warning, nil
	}

	dir, err := os.MkdirTemp("", "grepdry-")
	if err != nil {
		return Output{}, err
	}
	defer os.RemoveAll(dir)
	zr, err := gzip.NewReader(bytes.NewReader(typescriptParser))
	if err != nil {
		return Output{}, err
	}
	parser, err := io.ReadAll(zr)
	if err != nil {
		return Output{}, err
	}
	script := filepath.Join(dir, "extract.cjs")
	if err := os.WriteFile(filepath.Join(dir, "typescript.cjs"), parser, 0o600); err != nil {
		return Output{}, err
	}
	if err := os.WriteFile(script, typescriptScript, 0o600); err != nil {
		return Output{}, err
	}
	return runByProject(root, files, plan, func(j *job) ([]Entry, error) {
		entries, err := runJSONLines(root, j.files, j.rt.path, script)
		if err != nil {
			err = fmt.Errorf("%w\nParsed with %s", err, j.rt)
		}
		return entries, err
	})
}

// Node release lines by the codename nvm accepts in .nvmrc, such as lts/iron.
var nodeCodenames = map[string]int{
	"argon": 4, "boron": 6, "carbon": 8, "dubnium": 10, "erbium": 12, "fermium": 14,
	"gallium": 16, "hydrogen": 18, "iron": 20, "jod": 22, "krypton": 24,
}

var nodeToolchain = &toolchain{
	name:     "Node",
	envVar:   "GREPDRY_NODE",
	min:      version{18},
	commands: []string{"node"},
	installs: func() []string {
		h := home()
		globs := []string{
			filepath.Join(envOr("NVM_DIR", filepath.Join(h, ".nvm")), "versions", "node", "*", "bin", "node"),
			filepath.Join(envOr("FNM_DIR", filepath.Join(dataHome(), "fnm")), "node-versions", "*", "installation", "bin", "node"),
			filepath.Join(h, "Library", "Application Support", "fnm", "node-versions", "*", "installation", "bin", "node"),
			filepath.Join(envOr("VOLTA_HOME", filepath.Join(h, ".volta")), "tools", "image", "node", "*", "bin", "node"),
			filepath.Join(envOr("ASDF_DATA_DIR", filepath.Join(h, ".asdf")), "installs", "nodejs", "*", "bin", "node"),
			filepath.Join(envOr("MISE_DATA_DIR", filepath.Join(dataHome(), "mise")), "installs", "node", "*", "bin", "node"),
			filepath.Join(envOr("N_PREFIX", "/usr/local"), "n", "versions", "node", "*", "bin", "node"),
		}
		for _, prefix := range brewPrefixes() {
			globs = append(globs, filepath.Join(prefix, "opt", "node*", "bin", "node"))
		}
		return globs
	},
	searched:   "PATH, nvm, fnm, Volta, asdf, mise, n and Homebrew",
	probe:      []string{"-e", "process.stdout.write(process.versions.node + '\\n' + process.execPath + '\\n') // GREPDRY_PROBE"},
	spec:       nodeSpec,
	anyVersion: true,
	install: func(v version) string {
		major := v[:1].String()
		return fmt.Sprintf("install Node %s or newer (for example `nvm install %s`)", major, major)
	},
}

// nodeSpec reads the Node version a folder declares: a version manager's pin first,
// then package.json.
func nodeSpec(root, dir string) *requirement {
	src := func(name string) string { return path.Join(dir, name) }
	for _, name := range []string{".nvmrc", ".node-version"} {
		if r := nodePin(firstLineOf(readText(root, dir, name)), src(name)); r != nil {
			return r
		}
	}
	if r := nodePin(toolVersions(readText(root, dir, ".tool-versions"), "nodejs", "node"), src(".tool-versions")); r != nil {
		return r
	}
	for _, name := range []string{"mise.toml", ".mise.toml"} {
		if r := nodePin(tomlValue(readText(root, dir, name), "tools", "node"), src(name)); r != nil {
			return r
		}
	}
	var pkg struct {
		Engines struct{ Node string }
		Volta   struct{ Node string }
	}
	if raw := readText(root, dir, "package.json"); raw != "" && json.Unmarshal([]byte(raw), &pkg) == nil {
		if r := nodePin(pkg.Volta.Node, src("package.json")); r != nil {
			return r
		}
		return rangeReq(pkg.Engines.Node, src("package.json"))
	}
	return nil
}

// nodePin reads a pinned Node version such as "22.11.0", "v22" or "lts/iron". Aliases
// for the latest release, such as "node" or "lts/*", pin nothing.
func nodePin(spec, source string) *requirement {
	if len(spec) > 4 && spec[:4] == "lts/" {
		major, ok := nodeCodenames[spec[4:]]
		if !ok {
			return nil
		}
		return pin(fmt.Sprint(major), source, 1)
	}
	return pin(spec, source, 1)
}
