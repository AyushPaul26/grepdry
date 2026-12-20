package index

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rifflock/grepdry/internal/extract"
)

// ConfigName is the config file looked for at the repo root.
const ConfigName = "grepdry.json"

// Matches "ABC-123:", "ABC-123 - " and "(ABC-123)", but not names such as "UTF-8 text".
const defaultTicketPrefix = `^(?:\([A-Z][A-Z0-9]+-\d+\):?|[A-Z][A-Z0-9]+-\d+(?::|\s+[-—]\s|$))\s*(?:[-—]\s*)?`

// Config says which parts of a repo are indexed, and where the index goes.
type Config struct {
	OutDir            string  `json:"outDir,omitempty"`
	RegenerateCommand string  `json:"regenerateCommand,omitempty"`
	TicketPrefix      *string `json:"ticketPrefix,omitempty"`
	Limits            Limits  `json:"limits,omitzero"`
	Areas             []Area  `json:"areas"`

	ticket *regexp.Regexp
}

// Limits caps the length of index fields, in characters.
type Limits struct {
	Signature int `json:"signature,omitempty"`
	Doc       int `json:"doc,omitempty"`
}

// Area is one index file: the entries of one language, optionally narrowed to a
// directory and to certain kinds.
type Area struct {
	Name        string   `json:"name"`
	Lang        string   `json:"lang"`
	Root        string   `json:"root,omitempty"`
	Kinds       []string `json:"kinds,omitempty"`
	Exclude     []string `json:"exclude,omitempty"`
	Framework   string   `json:"framework,omitempty"`
	Description string   `json:"description,omitempty"`
	Ratchet     *bool    `json:"ratchet,omitempty"`

	exclude *regexp.Regexp
}

// Files a framework calls itself, so no other code can reuse them.
var frameworkEntryFiles = map[string][]string{
	"nextjs": {
		"**/app/**/{page,layout,template,loading,error,not-found,default,route,global-error}.{ts,tsx,js,jsx}",
		"{middleware,instrumentation,proxy}.{ts,js}",
	},
}

var areaName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
var kinds = map[string]bool{"function": true, "hook": true, "component": true, "class": true}

// LoadConfig reads grepdry.json, or detects a config when there is none.
func LoadConfig(root string) (*Config, error) {
	raw, err := os.ReadFile(filepath.Join(root, ConfigName))
	if errors.Is(err, fs.ErrNotExist) {
		return Detect(root)
	}
	if err != nil {
		return nil, err
	}
	var c Config
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", ConfigName, err)
	}
	if err := c.prepare(); err != nil {
		return nil, fmt.Errorf("%s: %w", ConfigName, err)
	}
	return &c, nil
}

// prepare fills in defaults and checks the config.
func (c *Config) prepare() error {
	if c.OutDir == "" {
		c.OutDir = "docs/code-index"
	}
	if !filepath.IsLocal(filepath.FromSlash(c.OutDir)) {
		return fmt.Errorf("outDir %q must be inside the repo", c.OutDir)
	}
	if c.RegenerateCommand == "" {
		c.RegenerateCommand = "grepdry generate"
	}
	if c.Limits.Signature == 0 {
		c.Limits.Signature = 200
	}
	if c.Limits.Doc == 0 {
		c.Limits.Doc = 220
	}
	if c.Limits.Signature < 20 || c.Limits.Doc < 20 {
		return errors.New("limits must be at least 20")
	}
	ticket := defaultTicketPrefix
	if c.TicketPrefix != nil {
		ticket = *c.TicketPrefix
	}
	var err error
	if c.ticket, err = regexp.Compile(ticket); err != nil {
		return fmt.Errorf("ticketPrefix: %w", err)
	}
	if len(c.Areas) == 0 {
		return errors.New("no areas to index")
	}
	seen := map[string]bool{}
	for i := range c.Areas {
		a := &c.Areas[i]
		if !areaName.MatchString(a.Name) {
			return fmt.Errorf("area name %q must use only letters, digits, '.', '_' and '-'", a.Name)
		}
		if key := strings.ToLower(a.Name); seen[key] {
			return fmt.Errorf("area %q is listed twice", a.Name)
		} else {
			seen[key] = true
		}
		lang, ok := extract.Languages[a.Lang]
		if !ok {
			return fmt.Errorf("area %q: unknown lang %q (use go, python, sql or ts)", a.Name, a.Lang)
		}
		for _, k := range a.Kinds {
			if !kinds[k] {
				return fmt.Errorf("area %q: unknown kind %q (use function, hook, component or class)", a.Name, k)
			}
		}
		if a.Root == "" {
			a.Root = "."
		}
		globs := append(append(append([]string{}, commonExcludes...), lang.Exclude...), a.Exclude...)
		if a.Framework != "" {
			entry, ok := frameworkEntryFiles[a.Framework]
			if !ok {
				return fmt.Errorf("area %q: unknown framework %q (use nextjs)", a.Name, a.Framework)
			}
			globs = append(globs, entry...)
		}
		if a.exclude, err = compileGlobs(globs); err != nil {
			return fmt.Errorf("area %q: exclude: %w", a.Name, err)
		}
	}
	return nil
}

func (a *Area) ratcheted() bool { return a.Ratchet == nil || *a.Ratchet }

// covers reports whether a file belongs to the area.
func (a *Area) covers(file string) bool {
	return hasExtension(file, extract.Languages[a.Lang].Extensions) && under(file, a.Root) && !a.exclude.MatchString(file)
}

// wants reports whether the area lists entries of this kind.
func (a *Area) wants(kind string) bool {
	if len(a.Kinds) == 0 {
		return true
	}
	for _, k := range a.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Detect builds a config from the languages found in a repo.
func Detect(root string) (*Config, error) {
	files, err := listFiles(root)
	if err != nil {
		return nil, err
	}
	framework, jsx := "", false
	for _, f := range files {
		if strings.HasPrefix(path.Base(f), "next.config.") {
			framework = "nextjs"
		}
	}
	candidates := []Area{
		{Name: "go", Lang: "go", Description: "Go functions"},
		{Name: "python", Lang: "python", Description: "Python functions and classes"},
		{Name: "sql", Lang: "sql", Description: "SQL functions and procedures"},
		{Name: "ts-functions", Lang: "ts", Kinds: []string{"function", "hook", "class"}, Framework: framework,
			Description: "exported TypeScript and JavaScript functions, hooks and classes"},
	}
	var c Config
	for _, a := range candidates {
		probe := Config{Areas: []Area{a}}
		if err := probe.prepare(); err != nil {
			return nil, err
		}
		found, outsideMigrations := false, false
		for _, f := range files {
			if !probe.Areas[0].covers(f) {
				continue
			}
			if a.Lang == "sql" {
				src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
				if err != nil {
					return nil, err
				}
				if !extract.DefinesSQLFunction(src) {
					continue
				}
				outsideMigrations = outsideMigrations || !strings.Contains("/"+f, "/migrations/")
			}
			found = true
			jsx = jsx || (a.Lang == "ts" && hasExtension(f, []string{".tsx", ".jsx"}))
		}
		if outsideMigrations {
			// Migrations repeat old versions of functions defined elsewhere.
			a.Exclude = []string{"**/migrations/**"}
		}
		if found {
			c.Areas = append(c.Areas, a)
		}
	}
	if jsx {
		c.Areas = append(c.Areas, Area{Name: "ts-components", Lang: "ts", Kinds: []string{"component"},
			Framework: framework, Description: "exported React components"})
	}
	if len(c.Areas) == 0 {
		return nil, errors.New("found no Go, Python, SQL functions, TypeScript or JavaScript to index here")
	}
	return &c, c.prepare()
}

// WriteConfig detects a config and saves it. It refuses to replace an existing file.
func WriteConfig(root string) error {
	c, err := Detect(root)
	if err != nil {
		return err
	}
	// Leave out the defaults so the file shows only what is specific to the repo.
	saved := Config{Areas: c.Areas}
	for i := range saved.Areas {
		if saved.Areas[i].Root == "." {
			saved.Areas[i].Root = ""
		}
	}
	raw, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, ConfigName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(raw, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
