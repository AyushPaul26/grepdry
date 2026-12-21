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

// Config says which parts of a repo are indexed, and where the index goes.
type Config struct {
	OutDir            string `json:"outDir,omitempty"`
	RegenerateCommand string `json:"regenerateCommand,omitempty"`
	TicketPattern     string `json:"ticketPattern,omitempty"`
	Limits            Limits `json:"limits,omitzero"`
	Areas             []Area `json:"areas"`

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
		// Metadata files: sitemap.ts, opengraph-image.tsx and the like.
		"**/app/**/{sitemap,robots,manifest,icon,apple-icon,opengraph-image,twitter-image}.{ts,tsx,js,jsx}",
		"{middleware,instrumentation,instrumentation-client,proxy}.{ts,js,mts,mjs}",
	},
}

var areaName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
var kinds = map[string]bool{
	"function": true, "method": true, "hook": true, "component": true, "class": true, "type": true, "constant": true,
}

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
	if c.TicketPattern != "" {
		var err error
		if c.ticket, err = regexp.Compile(c.TicketPattern); err != nil {
			return fmt.Errorf("ticketPattern: %w", err)
		}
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
				return fmt.Errorf("area %q: unknown kind %q (use function, method, hook, component, class, type or constant)", a.Name, k)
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
		var err error
		if a.exclude, err = compileGlobs(globs); err != nil {
			return fmt.Errorf("area %q: exclude: %w", a.Name, err)
		}
	}
	return nil
}

// ratcheted reports whether the area keeps a ceiling on undocumented entries.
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
		{Name: "ts-functions", Lang: "ts", Kinds: []string{"function", "method", "hook", "class", "constant"}, Framework: framework,
			Description: "exported TypeScript and JavaScript functions, classes, methods, hooks and constants"},
	}
	var c Config
	for _, a := range candidates {
		probe := Config{Areas: []Area{a}}
		if err := probe.prepare(); err != nil {
			return nil, err
		}
		found := false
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
			}
			found = true
			jsx = jsx || (a.Lang == "ts" && hasExtension(f, []string{".tsx", ".jsx"}))
		}
		if found {
			c.Areas = append(c.Areas, a)
		}
	}
	if jsx {
		c.Areas = append(c.Areas, Area{Name: "ts-components", Lang: "ts", Kinds: []string{"component"},
			Framework: framework, Description: "exported React components"})
	}
	if kits, err := uiKits(root, files); err != nil {
		return nil, err
	} else if len(kits) > 0 && hasTS(c.Areas) {
		// A vendored kit gets its own area, so agents still find its primitives but its
		// undocumented code doesn't hide the project's own in the ratchet.
		off := false
		for i := range c.Areas {
			if c.Areas[i].Lang == "ts" {
				for _, kit := range kits {
					c.Areas[i].Exclude = append(c.Areas[i].Exclude, kit+"/**")
				}
			}
		}
		for i, kit := range kits {
			name := "ts-ui"
			if len(kits) > 1 {
				name = fmt.Sprintf("ts-ui-%d", i+1)
			}
			c.Areas = append(c.Areas, Area{Name: name, Lang: "ts", Root: kit, Ratchet: &off,
				Description: "vendored UI primitives (shadcn/ui) in " + kit})
		}
	}
	if len(c.Areas) == 0 {
		return nil, errors.New("found no Go, Python, SQL functions, TypeScript or JavaScript to index here")
	}
	return &c, c.prepare()
}

// hasTS reports whether any area indexes TypeScript or JavaScript.
func hasTS(areas []Area) bool {
	for _, a := range areas {
		if a.Lang == "ts" {
			return true
		}
	}
	return false
}

// uiKits returns the folders that shadcn/ui copies its components into, as named by
// each components.json, when they hold files.
func uiKits(root string, files []string) ([]string, error) {
	var kits []string
	for _, f := range files {
		if path.Base(f) != "components.json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		var cfg struct {
			Schema   string `json:"$schema"`
			Tailwind any    `json:"tailwind"`
			Aliases  struct {
				UI         string `json:"ui"`
				Components string `json:"components"`
			} `json:"aliases"`
		}
		if json.Unmarshal(raw, &cfg) != nil || (!strings.Contains(cfg.Schema, "shadcn") && cfg.Tailwind == nil) {
			continue
		}
		ui := cfg.Aliases.UI
		if ui == "" && cfg.Aliases.Components != "" {
			ui = cfg.Aliases.Components + "/ui"
		}
		if ui == "" {
			ui = "components/ui"
		}
		// "@/components/ui" is relative to the project, or to its src folder.
		if i := strings.Index(ui, "/"); i >= 0 && strings.Trim(ui[:i], "@~#") == "" {
			ui = ui[i+1:]
		}
		dir := path.Dir(f)
		for _, cand := range []string{path.Join(dir, ui), path.Join(dir, "src", ui)} {
			if hasFilesUnder(files, cand) {
				kits = append(kits, cand)
				break
			}
		}
	}
	return kits, nil
}

// hasFilesUnder reports whether any file is inside dir.
func hasFilesUnder(files []string, dir string) bool {
	for _, f := range files {
		if strings.HasPrefix(f, dir+"/") {
			return true
		}
	}
	return false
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
