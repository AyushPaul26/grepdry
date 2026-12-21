package extract

import (
	"strconv"
	"strings"
)

// A version is a dotted release number such as 3.12.4. A partial version such as 3.12
// has fewer parts, and a part left out matches anything.
type version []int

// parseVersion reads the leading release number of s, such as 3.13 from "v3.13.0rc1"
// or "3.12.4/envs/web". It stops at the first part that is not a number.
func parseVersion(s string) (version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	var v version
	parts := strings.SplitN(s, ".", 4)
	for _, part := range parts[:min(3, len(parts))] {
		digits := 0
		for digits < len(part) && part[digits] >= '0' && part[digits] <= '9' {
			digits++
		}
		if digits == 0 {
			break
		}
		n, err := strconv.Atoi(part[:digits])
		if err != nil {
			break
		}
		v = append(v, n)
		if digits < len(part) {
			break
		}
	}
	return v, len(v) > 0
}

// String writes the version with dots, such as 3.12.
func (v version) String() string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

// cmp compares v with bound over the parts the bound has, so 3.12.4 equals 3.12.
func (v version) cmp(bound version) int {
	for i, b := range bound {
		n := 0
		if i < len(v) {
			n = v[i]
		}
		if n != b {
			if n < b {
				return -1
			}
			return 1
		}
	}
	return 0
}

// newer reports whether v is a later release than w, comparing every part.
func (v version) newer(w version) bool {
	for i := 0; i < max(len(v), len(w)); i++ {
		a, b := 0, 0
		if i < len(v) {
			a = v[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return a > b
		}
	}
	return false
}

// A clause is one comparison, such as >=3.12. Op "=" matches every release that
// starts with the version, so =3.12 matches 3.12.4.
type clause struct {
	op string // =, !=, >=, >, <=, <
	v  version
}

// allows reports whether v satisfies the comparison.
func (c clause) allows(v version) bool {
	n := v.cmp(c.v)
	switch c.op {
	case "=":
		return n == 0
	case "!=":
		return n != 0
	case ">=":
		return n >= 0
	case ">":
		return n > 0
	case "<=":
		return n <= 0
	case "<":
		return n < 0
	}
	return false
}

// A constraint is a version range such as ">=3.12,<4" or "^20 || ^22": any one of its
// alternatives, each a set of clauses that must all hold. It reads the Python
// (PEP 440) and npm (semver) range forms that projects use for their runtime.
type constraint [][]clause

// parseConstraint reads a range. It reports false when no part of it is a version,
// as with "lts/*" or "system".
func parseConstraint(spec string) (constraint, bool) {
	if strings.TrimSpace(spec) == "" {
		return nil, false
	}
	var c constraint
	for _, alt := range strings.Split(spec, "||") {
		var clauses []clause
		if lo, hi, ok := strings.Cut(alt, " - "); ok { // npm hyphen range
			a, okA := parseVersion(lo)
			b, okB := parseVersion(hi)
			if okA && okB {
				c = append(c, []clause{{">=", a}, {"<=", b}})
			}
			continue
		}
		tokens := strings.Fields(strings.ReplaceAll(alt, ",", " "))
		for i := 0; i < len(tokens); i++ {
			tok := tokens[i]
			if strings.Trim(tok, "<>=!~^") == "" && i+1 < len(tokens) { // ">= 3.10"
				tok += tokens[i+1]
				i++
			}
			parsed, ok := parseClause(tok)
			if !ok {
				return nil, false
			}
			clauses = append(clauses, parsed...)
		}
		c = append(c, clauses)
	}
	return c, len(c) > 0
}

// parseClause reads one comparison, expanding the shorthand forms into plain ones:
// ^3.11 is >=3.11 and =3, ~3.11 is >=3.11 and =3.11, ~=3.11 is >=3.11 and =3.
func parseClause(tok string) ([]clause, bool) {
	if tok == "*" || tok == "x" || tok == "X" {
		return nil, true
	}
	op := ""
	for _, o := range []string{"===", "~=", "==", ">=", "<=", "!=", ">", "<", "=", "^", "~"} {
		if strings.HasPrefix(tok, o) {
			op = o
			break
		}
	}
	v, ok := parseVersion(tok[len(op):])
	if !ok {
		return nil, false
	}
	switch op {
	case "", "=", "==", "===":
		return []clause{{"=", v}}, true
	case ">=", "<=", "!=", ">", "<":
		return []clause{{op, v}}, true
	case "^":
		keep := len(v)
		for i, n := range v {
			if n != 0 {
				keep = i + 1
				break
			}
		}
		return []clause{{">=", v}, {"=", v[:keep]}}, true
	case "~":
		return []clause{{">=", v}, {"=", v[:min(2, len(v))]}}, true
	case "~=":
		if len(v) < 2 {
			return nil, false
		}
		return []clause{{">=", v}, {"=", v[:len(v)-1]}}, true
	}
	return nil, false
}

// allows reports whether v satisfies any alternative of the range.
func (c constraint) allows(v version) bool {
	for _, alt := range c {
		ok := true
		for _, cl := range alt {
			ok = ok && cl.allows(v)
		}
		if ok {
			return true
		}
	}
	return false
}

// newEnough reports whether v meets the lower bounds of some alternative, ignoring
// its upper bounds. A newer runtime can still parse code written for an older one,
// so such a runtime is a fallback when none in the range is installed.
func (c constraint) newEnough(v version) bool {
	for _, alt := range c {
		ok := true
		for _, cl := range alt {
			switch cl.op {
			case "=", ">=", ">":
				ok = ok && v.cmp(cl.v) >= 0
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// lowest returns the smallest lower bound across the alternatives, for advice such as
// "install Python 3.12 or newer", or nil when there is none.
func (c constraint) lowest() version {
	var low version
	for _, alt := range c {
		var altLow version
		for _, cl := range alt {
			if (cl.op == "=" || cl.op == ">=" || cl.op == ">") && cl.v.newer(altLow) {
				altLow = cl.v
			}
		}
		if altLow == nil {
			return nil
		}
		if low == nil || low.newer(altLow) {
			low = altLow
		}
	}
	return low
}
