package extract

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const sqlName = "(?:[\"`\\[]?(\\w+)[\"`\\]]?\\.)?[\"`\\[]?(\\w+)[\"`\\]]?"

var (
	createFunction = regexp.MustCompile(`(?im)^[ \t]*CREATE\s+(?:OR\s+(?:REPLACE|ALTER)\s+)?(?:FUNCTION|PROCEDURE)\s+` + sqlName + `\s*\(`)
	commentOn      = regexp.MustCompile(`(?im)^[ \t]*COMMENT\s+ON\s+(?:FUNCTION|PROCEDURE|ROUTINE)\s+` + sqlName + `\s*`)
	returnsTable   = regexp.MustCompile(`(?i)^\s*RETURNS\s+TABLE\s*\(`)
	returnsType    = regexp.MustCompile(`(?i)^\s*RETURNS\s+([^\n;]+)`)
	returnsEnd     = regexp.MustCompile(`(?i)\s*(?:--|\$|\b(?:LANGUAGE|AS|IMMUTABLE|STABLE|VOLATILE|SECURITY|STRICT|PARALLEL|COST|ROWS|SET|CALLED|WINDOW|LEAKPROOF|RETURN|BEGIN)\b)`)
	isKeyword      = regexp.MustCompile(`(?i)^\s*IS\s+`)
	dollarQuote    = regexp.MustCompile(`^\$\w*\$`)
)

type sqlFunction struct {
	path, name, args, returns, doc string
}

// SQL extracts CREATE FUNCTION and CREATE PROCEDURE statements. Docs come from
// COMMENT ON, in any file, or from the -- lines directly above the statement.
func SQL(root string, files []string) ([]Entry, error) {
	var functions []sqlFunction
	var errs []error
	comments := map[string]map[int]string{} // name -> argument count -> text
	arities := map[string]map[int]bool{}
	for _, path := range files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		src := strings.ReplaceAll(string(raw), "\r\n", "\n")
		for _, m := range createFunction.FindAllStringSubmatchIndex(src, -1) {
			args, end := balanced(src, m[1])
			fn := sqlFunction{path: path, name: qualified(src, m), args: args, doc: dashesAbove(src, m[0])}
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
			functions = append(functions, fn)
			if arities[fn.name] == nil {
				arities[fn.name] = map[int]bool{}
			}
			arities[fn.name][countArgs(args)] = true
		}
		for _, m := range commentOn.FindAllStringSubmatchIndex(src, -1) {
			name, rest, arity := qualified(src, m), src[m[1]:], -1
			if strings.HasPrefix(rest, "(") {
				args, end := balanced(rest, 1)
				rest, arity = rest[end:], countArgs(args)
			}
			is := isKeyword.FindStringIndex(rest)
			if is == nil {
				continue
			}
			if comments[name] == nil {
				comments[name] = map[int]string{}
			}
			comments[name][arity] = sqlLiteral(rest[is[1]:])
		}
	}

	var entries []Entry
	for _, fn := range functions {
		doc, ok := comments[fn.name][countArgs(fn.args)]
		if !ok && len(comments[fn.name]) == 1 && len(arities[fn.name]) == 1 {
			// COMMENT ON may leave out the argument list, or its OUT arguments.
			for _, only := range comments[fn.name] {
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
