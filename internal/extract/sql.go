package extract

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const sqlName = "(?:[\"`\\[]?(\\w+)[\"`\\]]?\\.)?[\"`\\[]?(\\w+)[\"`\\]]?"

var (
	createFunction = regexp.MustCompile(`(?im)^[ \t]*CREATE\s+(?:OR\s+(?:REPLACE|ALTER)\s+)?(?:FUNCTION|PROCEDURE)\s+` + sqlName + `\s*\(`)
	dropFunction   = regexp.MustCompile(`(?im)^[ \t]*DROP\s+(?:FUNCTION|PROCEDURE|ROUTINE)\s+(?:IF\s+EXISTS\s+)?`)
	leadingName    = regexp.MustCompile(`^\s*` + sqlName)
	commentOn      = regexp.MustCompile(`(?im)^[ \t]*COMMENT\s+ON\s+(?:FUNCTION|PROCEDURE|ROUTINE)\s+` + sqlName + `\s*`)
	returnsTable   = regexp.MustCompile(`(?i)^\s*RETURNS\s+TABLE\s*\(`)
	returnsType    = regexp.MustCompile(`(?i)^\s*RETURNS\s+([^\n;]+)`)
	returnsEnd     = regexp.MustCompile(`(?i)\s*(?:--|\$|\b(?:LANGUAGE|AS|IMMUTABLE|STABLE|VOLATILE|SECURITY|STRICT|PARALLEL|COST|ROWS|SET|CALLED|WINDOW|LEAKPROOF|RETURN|BEGIN)\b)`)
	isKeyword      = regexp.MustCompile(`(?i)^\s*IS\s+`)
	dollarQuote    = regexp.MustCompile(`^\$\w*\$`)
)

// sqlFunction is one CREATE FUNCTION or CREATE PROCEDURE statement.
type sqlFunction struct {
	path, name, args, returns, doc string
}

// key identifies a function the way DROP FUNCTION does: its name and, here, its
// number of arguments.
func (fn sqlFunction) key() string {
	return strings.ToLower(fn.name) + "/" + strconv.Itoa(countArgs(fn.args))
}

// A sqlFile is one SQL file, or the up half of a migration that also holds its down.
type sqlFile struct {
	path, src string
	stream    string // the migrations folder it belongs to, or "" for a schema file
}

// SQL extracts CREATE FUNCTION and CREATE PROCEDURE statements, as the database has
// them now. Files in a migrations folder are replayed in order, so the latest
// definition wins and DROP FUNCTION removes one; down migrations are skipped. A
// function also defined outside migrations, as in a declarative schema folder, is
// indexed from there. Docs come from COMMENT ON, in any file, or from the -- lines
// directly above the statement.
func SQL(root string, paths []string) ([]Entry, error) {
	var files []sqlFile
	var errs []error
	for _, p := range paths {
		stream := migrationStream(p)
		if stream != "" && isDownMigration(p) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		src := strings.ReplaceAll(string(raw), "\r\n", "\n")
		if stream != "" {
			src = upSections(src)
		}
		files = append(files, sqlFile{path: p, src: src, stream: stream})
	}
	// Migrations first, each folder in the order it runs; schema files last, so their
	// definitions and comments win.
	sort.SliceStable(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if (a.stream == "") != (b.stream == "") {
			return b.stream == ""
		}
		if a.stream != b.stream {
			return a.stream < b.stream
		}
		return migrationLess(a.path, b.path)
	})

	var schema []sqlFunction
	defined := map[string]bool{}                   // keys defined in schema files
	streams := map[string]map[string]sqlFunction{} // migrations folder -> key -> function
	comments := map[string]map[int]string{}        // lowercase name -> argument count -> text
	for _, f := range files {
		for _, ev := range sqlEvents(f) {
			switch {
			case ev.create != nil && f.stream == "":
				schema = append(schema, *ev.create)
				defined[ev.create.key()] = true
			case ev.create != nil:
				if streams[f.stream] == nil {
					streams[f.stream] = map[string]sqlFunction{}
				}
				streams[f.stream][ev.create.key()] = *ev.create
			case ev.drop != "" && f.stream != "":
				for key := range streams[f.stream] {
					if key == ev.drop || (ev.arity < 0 && strings.HasPrefix(key, ev.drop+"/")) {
						delete(streams[f.stream], key)
					}
				}
				if ev.arity < 0 {
					delete(comments, ev.drop)
				} else {
					delete(comments[strings.SplitN(ev.drop, "/", 2)[0]], ev.arity)
				}
			case ev.comment != "":
				if comments[ev.comment] == nil {
					comments[ev.comment] = map[int]string{}
				}
				comments[ev.comment][ev.arity] = ev.text
			}
		}
	}

	functions := schema
	for _, fns := range streams {
		for key, fn := range fns {
			if !defined[key] {
				functions = append(functions, fn)
			}
		}
	}
	arities := map[string]map[int]bool{}
	for _, fn := range functions {
		name := strings.ToLower(fn.name)
		if arities[name] == nil {
			arities[name] = map[int]bool{}
		}
		arities[name][countArgs(fn.args)] = true
	}
	var entries []Entry
	for _, fn := range functions {
		name := strings.ToLower(fn.name)
		doc, ok := comments[name][countArgs(fn.args)]
		if !ok && len(comments[name]) == 1 && len(arities[name]) == 1 {
			// COMMENT ON may leave out the argument list, or its OUT arguments.
			for _, only := range comments[name] {
				doc = only
			}
		}
		if doc == "" {
			doc = fn.doc
		}
		sig := fn.name + "(" + unquoteIdentifiers(fn.args) + ")"
		if fn.returns != "" {
			sig += " → " + unquoteIdentifiers(strings.TrimSpace(fn.returns))
		}
		entries = append(entries, Entry{Kind: "function", Path: fn.path, Sig: sig, Doc: doc})
	}
	return entries, errors.Join(errs...)
}

// A sqlEvent is one statement that changes the functions: a CREATE, a DROP of one
// function (drop is its key, or its lowercase name when arity is -1), or a COMMENT ON
// (comment is the lowercase name, arity -1 when no argument list was given).
type sqlEvent struct {
	offset  int
	create  *sqlFunction
	drop    string
	comment string
	arity   int
	text    string
}

// sqlEvents returns a file's statements in the order they appear.
func sqlEvents(f sqlFile) []sqlEvent {
	src := f.src
	var events []sqlEvent
	for _, m := range createFunction.FindAllStringSubmatchIndex(src, -1) {
		args, end := balanced(src, m[1])
		fn := sqlFunction{path: f.path, name: qualified(src, m), args: args, doc: dashesAbove(src, m[0])}
		if strings.HasPrefix(strings.ToLower(fn.name), "pg_temp.") {
			continue // lives only for one session, as in a one-off script
		}
		rest := src[end:]
		if t := returnsTable.FindStringIndex(rest); t != nil {
			cols, _ := balanced(rest, t[1])
			fn.returns = "TABLE(" + cols + ")"
		} else if t := returnsType.FindStringSubmatch(rest); t != nil {
			fn.returns = t[1]
			if cut := returnsEnd.FindStringIndex(fn.returns); cut != nil {
				fn.returns = fn.returns[:cut[0]]
			}
		}
		events = append(events, sqlEvent{offset: m[0], create: &fn})
	}
	for _, m := range dropFunction.FindAllStringIndex(src, -1) {
		// DROP FUNCTION may name several functions, each with or without arguments.
		rest := src[m[1]:]
		for {
			n := leadingName.FindStringSubmatchIndex(rest)
			if n == nil {
				break
			}
			name, arity := strings.ToLower(qualified(rest, n)), -1
			rest = rest[n[1]:]
			if t := strings.TrimLeft(rest, " \t\n"); strings.HasPrefix(t, "(") {
				args, end := balanced(t, 1)
				rest, arity = t[end:], countArgs(args)
			}
			ev := sqlEvent{offset: m[0], drop: name, arity: arity}
			if arity >= 0 {
				ev.drop = name + "/" + strconv.Itoa(arity)
			}
			events = append(events, ev)
			t := strings.TrimLeft(rest, " \t\n")
			if !strings.HasPrefix(t, ",") {
				break
			}
			rest = t[1:]
		}
	}
	for _, m := range commentOn.FindAllStringSubmatchIndex(src, -1) {
		name, rest, arity := strings.ToLower(qualified(src, m)), src[m[1]:], -1
		if strings.HasPrefix(rest, "(") {
			args, end := balanced(rest, 1)
			rest, arity = rest[end:], countArgs(args)
		}
		is := isKeyword.FindStringIndex(rest)
		if is == nil {
			continue
		}
		events = append(events, sqlEvent{offset: m[0], comment: name, arity: arity, text: sqlLiteral(rest[is[1]:])})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].offset < events[j].offset })
	return events
}

// migrationStream returns the migrations folder a file belongs to, such as
// "supabase/migrations", or "" when it is not in one.
func migrationStream(p string) string {
	parts := strings.Split(p, "/")
	for i := len(parts) - 2; i >= 0; i-- {
		switch strings.ToLower(parts[i]) {
		case "migrations", "migration", "migrate":
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

var flywayUndo = regexp.MustCompile(`(?i)^U\d[\w.]*__`)

// isDownMigration reports whether a migration file undoes another, as down.sql in
// Diesel, *.down.sql in golang-migrate and U1__*.sql in Flyway do.
func isDownMigration(p string) bool {
	base := strings.ToLower(path.Base(p))
	return base == "down.sql" || strings.HasSuffix(base, ".down.sql") || strings.HasSuffix(base, "_down.sql") ||
		flywayUndo.MatchString(base)
}

var sectionMarker = regexp.MustCompile(`(?im)^[ \t]*--[ \t]*(?:migrate:|\+goose[ \t]+)(up|down)\b.*$`)

// upSections drops the down sections of a file that holds both, as dbmate's
// "-- migrate:down" and goose's "-- +goose Down" mark them.
func upSections(src string) string {
	marks := sectionMarker.FindAllStringSubmatchIndex(src, -1)
	if marks == nil {
		return src
	}
	var b strings.Builder
	b.WriteString(src[:marks[0][0]])
	for i, m := range marks {
		end := len(src)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		// The marker line itself becomes blank, so it is not read as a doc comment.
		if strings.EqualFold(src[m[2]:m[3]], "up") {
			b.WriteString(src[m[1]:end])
		} else {
			b.WriteString(strings.Repeat("\n", strings.Count(src[m[1]:end], "\n")))
		}
	}
	return b.String()
}

// migrationLess orders migration files as their tools run them: by the numbers in
// their names, so V2 comes before V10, with Flyway's repeatable R__ files last.
func migrationLess(a, b string) bool {
	ra := strings.HasPrefix(strings.ToUpper(path.Base(a)), "R__")
	rb := strings.HasPrefix(strings.ToUpper(path.Base(b)), "R__")
	if ra != rb {
		return rb
	}
	return naturalLess(a, b)
}

// naturalLess compares strings with runs of digits compared as numbers.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			// _ sorts first, so Flyway's V1__x runs before V1.1__y.
			if a[0] == '_' || b[0] == '_' {
				return a[0] == '_'
			}
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// digitRun returns the length of the run of digits at the start of s.
func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

var plainIdentifier = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)

// unquoteIdentifiers drops the double quotes from lowercase identifiers, which mean the
// same without them, so the "text" and "public"."users" that pg_dump and Supabase write
// read as text and public.users. Quoted strings are left as they are.
func unquoteIdentifiers(sql string) string {
	var b strings.Builder
	for i := 0; i < len(sql); i++ {
		switch sql[i] {
		case '\'':
			end := i + 1
			for end < len(sql) && (sql[end] != '\'' || (end+1 < len(sql) && sql[end+1] == '\'')) {
				if sql[end] == '\'' {
					end++
				}
				end++
			}
			end = min(end+1, len(sql))
			b.WriteString(sql[i:end])
			i = end - 1
		case '"':
			if end := strings.IndexByte(sql[i+1:], '"'); end >= 0 && plainIdentifier.MatchString(sql[i+1:i+1+end]) {
				b.WriteString(sql[i+1 : i+1+end])
				i += end + 1
				continue
			}
			b.WriteByte(sql[i])
		default:
			b.WriteByte(sql[i])
		}
	}
	return b.String()
}

// DefinesSQLFunction reports whether SQL source creates a function or procedure.
func DefinesSQLFunction(src []byte) bool { return createFunction.Match(src) }

// qualified returns the matched name, with its schema unless that is the default one.
func qualified(src string, m []int) string {
	name := src[m[4]:m[5]]
	if m[2] < 0 {
		return name
	}
	switch schema := src[m[2]:m[3]]; strings.ToLower(schema) {
	case "public", "dbo":
		return name
	default:
		return schema + "." + name
	}
}

// balanced reads from just after an opening parenthesis to its match. It returns the
// text between them without comments, and the offset after the closing parenthesis.
func balanced(src string, start int) (string, int) {
	var out strings.Builder
	depth := 1
	for i := start; i < len(src); i++ {
		switch c := src[i]; {
		case c == '\'' || c == '"':
			end := strings.IndexByte(src[i+1:], c)
			if end < 0 {
				return out.String(), len(src)
			}
			out.WriteString(src[i : i+end+2])
			i += end + 1
			continue
		case strings.HasPrefix(src[i:], "--"):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				return out.String(), len(src)
			}
			i += end - 1
			continue
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i:], "*/")
			if end < 0 {
				return out.String(), len(src)
			}
			i += end + 1
			continue
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return out.String(), i + 1
			}
		}
		out.WriteByte(src[i])
	}
	return out.String(), len(src)
}

// countArgs counts the top-level, comma-separated items in an argument list.
func countArgs(args string) int {
	if strings.TrimSpace(args) == "" {
		return 0
	}
	count, depth, quoted := 1, 0, false
	for _, c := range args {
		switch {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			count++
		}
	}
	return count
}

// sqlLiteral decodes a string literal: '…' segments, which SQL joins when they are
// adjacent, or a dollar-quoted string. Anything else, such as NULL, gives "".
func sqlLiteral(src string) string {
	if tag := dollarQuote.FindString(src); tag != "" {
		body, _, _ := strings.Cut(src[len(tag):], tag)
		return body
	}
	var out strings.Builder
	for {
		src = strings.TrimLeft(src, " \t\n")
		if len(src) > 1 && (src[0] == 'E' || src[0] == 'e') && src[1] == '\'' {
			src = src[1:]
		}
		if !strings.HasPrefix(src, "'") {
			return out.String()
		}
		i := 1
		for i < len(src) {
			if src[i] == '\'' {
				if i+1 < len(src) && src[i+1] == '\'' {
					i++
				} else {
					break
				}
			}
			out.WriteByte(src[i])
			i++
		}
		if i >= len(src) {
			return out.String()
		}
		src = src[i+1:]
	}
}

// dashesAbove returns the run of -- comment lines directly above an offset.
func dashesAbove(src string, offset int) string {
	lines := strings.Split(src[:offset], "\n")
	lines = lines[:len(lines)-1] // the text before the statement on its own line
	start := len(lines)
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "--") {
		start--
	}
	var doc []string
	for _, line := range lines[start:] {
		doc = append(doc, strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-")))
	}
	return strings.Join(doc, "\n")
}
