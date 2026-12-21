package extract

import (
	_ "embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

//go:embed extract.py
var pythonScript string

// Python extracts top-level functions and classes using the interpreter's own ast
// module. The indexed code is parsed, never imported or run. Each project is parsed
// by the Python it declares, since newer syntax fails to parse on older versions.
func Python(root string, files []string) (Output, error) {
	r := newResolver(pythonToolchain, root)
	return runByProject(root, files, func(dir string) (*job, string, error) {
		rt, warning, err := r.runtimeFor(dir)
		if err != nil {
			return nil, "", err
		}
		return &job{rt: rt, key: rt.path}, warning, nil
	}, func(j *job) ([]Entry, error) {
		// -I keeps modules in the indexed repo from shadowing the standard library.
		entries, err := runJSONLines(root, j.files, j.rt.path, "-I", "-W", "ignore", "-c", pythonScript)
		if err != nil {
			err = fmt.Errorf("%w\nParsed with %s. If that Python is too old for the code, declare the version the project needs (requires-python or .python-version) or set GREPDRY_PYTHON; if the file is not meant to parse, add it to the area's \"exclude\"", err, j.rt)
		}
		return entries, err
	})
}

var pythonVersioned = regexp.MustCompile(`^python3\.\d+(\.exe)?$`)

var pythonToolchain = &toolchain{
	name:   "Python",
	envVar: "GREPDRY_PYTHON",
	min:    version{3, 9},
	commands: func() []string {
		names := []string{"python3", "python"}
		for minor := 9; minor <= 20; minor++ {
			names = append(names, fmt.Sprintf("python3.%d", minor))
		}
		return names
	}(),
	installs: func() []string {
		h := home()
		globs := []string{
			filepath.Join(envOr("PYENV_ROOT", filepath.Join(h, ".pyenv")), "versions", "*", "bin", "python3"),
			filepath.Join(envOr("UV_PYTHON_INSTALL_DIR", filepath.Join(dataHome(), "uv", "python")), "*", "bin", "python3"),
			filepath.Join(envOr("ASDF_DATA_DIR", filepath.Join(h, ".asdf")), "installs", "python", "*", "bin", "python3"),
			filepath.Join(envOr("MISE_DATA_DIR", filepath.Join(dataHome(), "mise")), "installs", "python", "*", "bin", "python3"),
			filepath.Join(h, "miniconda3", "bin", "python3"),
			filepath.Join(h, "miniforge3", "bin", "python3"),
			filepath.Join(h, "anaconda3", "bin", "python3"),
		}
		// Homebrew and python.org installs keep every version side by side.
		for _, prefix := range brewPrefixes() {
			dir := filepath.Join(prefix, "bin")
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if pythonVersioned.MatchString(e.Name()) {
					globs = append(globs, filepath.Join(dir, e.Name()))
				}
			}
		}
		return globs
	},
	searched: "PATH, pyenv, uv, asdf, mise, conda and Homebrew",
	probe:    []string{"-I", "-c", "import sys; sys.stdout.write('%d.%d.%d\\n%s\\n' % (sys.version_info[0], sys.version_info[1], sys.version_info[2], sys.executable))  # GREPDRY_PROBE"},
	spec:     pythonSpec,
	venv: func(dir string) string {
		for _, env := range []string{".venv", "venv"} {
			if _, err := os.Stat(filepath.Join(dir, env, "pyvenv.cfg")); err != nil {
				continue
			}
			for _, exe := range []string{"bin/python3", "bin/python", "Scripts/python.exe"} {
				p := filepath.Join(dir, env, filepath.FromSlash(exe))
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
		return ""
	},
	install: func(v version) string {
		minor := v[:min(2, len(v))].String()
		return fmt.Sprintf("install Python %s or newer (for example `uv python install %s` or `pyenv install %s`)", minor, minor, minor)
	},
}

// pythonSpec reads the Python version a folder declares. Version pins (pyenv, asdf,
// mise, Pipenv) come before the ranges a package allows (requires-python, Poetry).
func pythonSpec(root, dir string) *requirement {
	src := func(name string) string { return path.Join(dir, name) }
	if v := firstLineOf(readText(root, dir, ".python-version")); v != "" {
		if r := pin(v, src(".python-version"), 2); r != nil {
			return r
		}
	}
	if v := toolVersions(readText(root, dir, ".tool-versions"), "python"); v != "" {
		if r := pin(v, src(".tool-versions"), 2); r != nil {
			return r
		}
	}
	for _, name := range []string{"mise.toml", ".mise.toml"} {
		if v := tomlValue(readText(root, dir, name), "tools", "python"); v != "" {
			if r := pin(v, src(name), 2); r != nil {
				return r
			}
		}
	}
	if pipfile := readText(root, dir, "Pipfile"); pipfile != "" {
		for _, key := range []string{"python_version", "python_full_version"} {
			if r := pin(tomlValue(pipfile, "requires", key), src("Pipfile"), 2); r != nil {
				return r
			}
		}
	}
	pyproject := readText(root, dir, "pyproject.toml")
	if r := rangeReq(tomlValue(pyproject, "project", "requires-python"), src("pyproject.toml")); r != nil {
		return r
	}
	return rangeReq(tomlValue(pyproject, "tool.poetry.dependencies", "python"), src("pyproject.toml"))
}
