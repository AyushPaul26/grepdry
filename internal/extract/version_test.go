package extract

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConstraints(t *testing.T) {
	for spec, cases := range map[string]map[string]bool{
		">=3.12":          {"3.11.9": false, "3.12.0": true, "3.13.1": true},
		">=3.10,<3.13":    {"3.9.6": false, "3.12.8": true, "3.13.0": false},
		">= 3.10, < 4":    {"3.10.0": true, "4.0.0": false},
		"~=3.11":          {"3.10.4": false, "3.11.0": true, "3.14.0": true, "4.0.0": false},
		"~=3.11.2":        {"3.11.1": false, "3.11.9": true, "3.12.0": false},
		"==3.12.*":        {"3.12.4": true, "3.13.0": false},
		"^3.11":           {"3.10.0": false, "3.11.2": true, "3.15.0": true},
		"~3.11":           {"3.11.9": true, "3.12.0": false},
		"!=3.12,>=3.11":   {"3.12.1": false, "3.13.0": true},
		"^20 || ^22":      {"18.20.5": false, "20.11.0": true, "21.0.0": false, "22.22.0": true},
		">=18 <21":        {"18.0.0": true, "20.9.0": true, "21.1.0": false},
		"20.x":            {"20.1.0": true, "22.0.0": false},
		"18 - 20":         {"17.9.0": false, "19.0.0": true, "20.5.0": true, "21.0.0": false},
		"*":               {"3.9.6": true},
		">3.11":           {"3.11.5": false, "3.12.0": true},
		"<=3.12":          {"3.12.9": true, "3.13.0": false},
		"===3.12.4":       {"3.12.4": true, "3.12.5": false},
		">=3.12.0rc1, <4": {"3.12.0": true},
	} {
		c, ok := parseConstraint(spec)
		if !ok {
			t.Errorf("%q did not parse", spec)
			continue
		}
		for raw, want := range cases {
			v, _ := parseVersion(raw)
			if got := c.allows(v); got != want {
				t.Errorf("%q allows %s = %v, want %v", spec, raw, got, want)
			}
		}
	}
	for _, spec := range []string{"", "lts/*", "system", "latest"} {
		if _, ok := parseConstraint(spec); ok {
			t.Errorf("%q parsed, want no constraint", spec)
		}
	}
}

func TestNewEnoughIgnoresUpperBounds(t *testing.T) {
	c, _ := parseConstraint(">=3.10,<3.12")
	for raw, want := range map[string]bool{"3.9.6": false, "3.11.0": true, "3.14.0": true} {
		v, _ := parseVersion(raw)
		if got := c.newEnough(v); got != want {
			t.Errorf("newEnough(%s) = %v, want %v", raw, got, want)
		}
	}
	if got := c.lowest().String(); got != "3.10" {
		t.Errorf("lowest = %s, want 3.10", got)
	}
}

func TestPins(t *testing.T) {
	for spec, want := range map[string]string{
		"3.12.4": "3.12", "3.12.4/envs/web": "3.12", "3.13": "3.13", "pypy3.10": "",
	} {
		r := pin(spec, ".python-version", 2)
		if got := ""; r != nil {
			got = r.spec
			if got != want {
				t.Errorf("pin(%q) = %q, want %q", spec, got, want)
			}
		} else if want != "" {
			t.Errorf("pin(%q) = nil, want %q", spec, want)
		}
	}
	for spec, want := range map[string]string{
		"v22.11.0": "22", "20": "20", "lts/iron": "20", "lts/*": "", "node": "",
	} {
		r := nodePin(spec, ".nvmrc")
		switch {
		case r == nil && want != "":
			t.Errorf("nodePin(%q) = nil, want %q", spec, want)
		case r != nil && r.spec != want:
			t.Errorf("nodePin(%q) = %q, want %q", spec, r.spec, want)
		}
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPythonSpec(t *testing.T) {
	for name, files := range map[string]map[string]string{
		">=3.12": {"pyproject.toml": "[project]\nname = \"x\"\nrequires-python = \">=3.12\"\n\n[project.optional-dependencies]\nrequires-python = \"no\"\n"},
		"^3.11":  {"pyproject.toml": "[tool.poetry.dependencies]\npython = \"^3.11\"\n"},
		"3.12":   {".python-version": "# comment\n3.12.4\n", "pyproject.toml": "[project]\nrequires-python = \">=3.9\"\n"},
		"3.10":   {".tool-versions": "nodejs 22.1.0\npython 3.10.14\n"},
		"3.13":   {"mise.toml": "[tools]\npython = \"3.13\"\nnode = \"22\"\n"},
		"3.11":   {"Pipfile": "[requires]\npython_version = \"3.11\"\n"},
	} {
		dir := t.TempDir()
		for file, text := range files {
			write(t, dir, file, text)
		}
		r := pythonSpec(dir, ".")
		if r == nil || r.spec != name {
			t.Errorf("%v: got %+v, want %s", files, r, name)
		}
	}
	if r := pythonSpec(t.TempDir(), "."); r != nil {
		t.Errorf("empty folder: got %+v", r)
	}
}

func TestNodeSpec(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"20":     {".nvmrc": "lts/iron\n", "package.json": `{"engines":{"node":">=18"}}`},
		"22":     {".node-version": "v22.11.0\n"},
		">=18":   {"package.json": `{"engines":{"node":">=18"}}`},
		"24":     {"package.json": `{"volta":{"node":"24.1.0"},"engines":{"node":">=18"}}`},
		"21":     {".tool-versions": "nodejs 21.7.3\n"},
		"^20.11": {"package.json": `{"name":"x","engines":{"node":"^20.11"}}`},
	} {
		dir := t.TempDir()
		for file, text := range files {
			write(t, dir, file, text)
		}
		r := nodeSpec(dir, ".")
		if r == nil || r.spec != name {
			t.Errorf("%v: got %+v, want %s", files, r, name)
		}
	}
}
