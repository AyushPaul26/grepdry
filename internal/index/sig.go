package index

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// fitSignature shortens a signature to at most limit characters. It drops what
// matters least first: default values, then SQL's long type names and casts, then
// long inline object types. Only then does it cut the parameters, in the middle, so
// the name and the return type stay.
func fitSignature(sig string, limit int) string {
	if utf8.RuneCountInString(sig) <= limit {
		return sig
	}
	for _, shrink := range []func(string) string{dropDefaults, shortenSQLTypes} {
		if sig = shrink(sig); utf8.RuneCountInString(sig) <= limit {
			return sig
		}
	}
	if lo, _, ok := paramsSpan(sig); !ok || strings.Contains(sig[:lo], " = ") {
		// A constant's value, not a parameter list: cut it plainly.
		return truncate(sig, limit)
	}
	for utf8.RuneCountInString(sig) > limit {
		shorter := collapseLongestObject(sig)
		if shorter == sig {
			break
		}
		sig = shorter
	}
	if utf8.RuneCountInString(sig) <= limit {
		return sig
	}
	if lo, hi, ok := paramsSpan(sig); ok {
		head, params, tail := sig[:lo], sig[lo:hi], sig[hi:]
		budget := limit - utf8.RuneCountInString(head) - utf8.RuneCountInString(tail) - 1
		if budget >= 10 {
			return head + strings.TrimRight(string([]rune(params)[:budget]), " ,") + "…" + tail
		}
	}
	return truncate(sig, limit)
}

// paramsSpan returns the offsets just inside the parentheses of a signature's
// parameter list, skipping a Go receiver such as (*Store).
func paramsSpan(sig string) (int, int, bool) {
	from := 0
	if strings.HasPrefix(sig, "(") {
		end := matchClose(sig, 0)
		if end < 0 {
			return 0, 0, false
		}
		from = end + 1
	}
	open := strings.IndexByte(sig[from:], '(')
	if open < 0 {
		return 0, 0, false
	}
	open += from
	end := matchClose(sig, open)
	if end < 0 {
		return 0, 0, false
	}
	return open + 1, end, true
}

// matchClose returns the offset of the bracket that closes the one at open, skipping
// quoted text, or -1.
func matchClose(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch c := s[i]; c {
		case '\'', '"', '`':
			j := strings.IndexByte(s[i+1:], c)
			if j < 0 {
				return -1
			}
			i += j + 1
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// dropDefaults removes default values from a parameter list: "= 100" in TypeScript
// and Python, including inside a destructured parameter, and "DEFAULT NULL" in SQL.
func dropDefaults(sig string) string {
	lo, hi, ok := paramsSpan(sig)
	if !ok {
		return sig
	}
	out := []byte(sig[:lo])
	for i := lo; i < hi; i++ {
		c := sig[i]
		if c == '\'' || c == '"' || c == '`' {
			j := strings.IndexByte(sig[i+1:hi], c)
			if j < 0 {
				out = append(out, sig[i:hi]...)
				break
			}
			out = append(out, sig[i:i+j+2]...)
			i += j + 1
			continue
		}
		if isDefault(sig, i) {
			out = []byte(strings.TrimRight(string(out), " "))
			i = defaultEnd(sig, i, hi) - 1
			continue
		}
		out = append(out, c)
	}
	return string(append(out, sig[hi:]...))
}

// isDefault reports whether a default value starts at offset i: an "=" that is not
// part of =>, ==, !=, <= or >=, or the word DEFAULT.
func isDefault(s string, i int) bool {
	if s[i] == '=' {
		prev, next := byte(' '), byte(' ')
		if i > 0 {
			prev = s[i-1]
		}
		if i+1 < len(s) {
			next = s[i+1]
		}
		return !strings.ContainsRune("=!<>", rune(prev)) && next != '=' && next != '>'
	}
	const word = "DEFAULT"
	return i > 0 && s[i-1] == ' ' && i+len(word) < len(s) && s[i+len(word)] == ' ' &&
		strings.EqualFold(s[i:i+len(word)], word)
}

// defaultEnd returns the offset where a default value starting at i ends: the next
// comma or closing bracket at its own depth, or hi.
func defaultEnd(s string, i, hi int) int {
	depth, angle := 0, 0
	for ; i < hi; i++ {
		switch c := s[i]; {
		case c == '\'' || c == '"' || c == '`':
			j := strings.IndexByte(s[i+1:hi], c)
			if j < 0 {
				return hi
			}
			i += j + 1
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			if depth == 0 {
				return i
			}
			depth--
		case c == '<' && i > 0 && isWordByte(s[i-1]):
			angle++
		case c == '>' && angle > 0 && s[i-1] != '=':
			angle--
		case c == ',' && depth == 0 && angle == 0:
			return i
		}
	}
	return hi
}

// isWordByte reports whether c can be part of an identifier.
func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

var sqlTypes = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?i)\btimestamp with time zone\b`), "timestamptz"},
	{regexp.MustCompile(`(?i)\btimestamp without time zone\b`), "timestamp"},
	{regexp.MustCompile(`(?i)\btime with time zone\b`), "timetz"},
	{regexp.MustCompile(`(?i)\bcharacter varying\b`), "varchar"},
	{regexp.MustCompile(`::"?[\w.]+"?(?:\[\])?`), ""}, // casts such as ::uuid
}

// shortenSQLTypes writes SQL's long type names the short way Postgres also accepts.
func shortenSQLTypes(sig string) string {
	for _, t := range sqlTypes {
		sig = t.re.ReplaceAllString(sig, t.with)
	}
	return sig
}

// collapseLongestObject replaces the longest {…} group, such as an inline object
// type, with {…}. It returns sig unchanged when there is nothing left to collapse.
func collapseLongestObject(sig string) string {
	best, bestEnd := -1, -1
	for i := 0; i < len(sig); i++ {
		if sig[i] != '{' {
			continue
		}
		end := matchClose(sig, i)
		if end < 0 || sig[i+1:end] == "…" {
			continue
		}
		if best < 0 || end-i > bestEnd-best {
			best, bestEnd = i, end
		}
	}
	if best < 0 {
		return sig
	}
	return sig[:best] + "{…}" + sig[bestEnd+1:]
}
