package index

import (
	"regexp"
	"strings"
	"unicode"
)

const undocumented = "(undocumented)"

var (
	trailingComma = regexp.MustCompile(`,\s*\n\s*([)\]}>])`)
	afterOpen     = regexp.MustCompile(`([(\[<])\s*\n\s*`)
	beforeClose   = regexp.MustCompile(`\s*\n\s*([)\]>])`)
	sentenceEnd   = regexp.MustCompile("[.!?][)\\]\"'`*]*(?:\\s|$)")
	initials      = regexp.MustCompile(`^(?:\pL\.)+\pL$`) // e.g, i.e, U.S
	listItem      = regexp.MustCompile(`^\s*(?:[-*•+]|\d+[.)])\s`)
	plainCapital  = regexp.MustCompile(`^\p{Lu}\p{Ll}*(?:[\s,:]|$)`)
	bareURL       = regexp.MustCompile(`^https?://\S+$`)
	// "@deprecated Use X", "Deprecated: Use X" or ".. deprecated:: 2.1 Use X".
	deprecatedLine = regexp.MustCompile(`^\s*(?:@deprecated\b|Deprecated:|\.\. deprecated::(?:\s+v?\d[\w.]*)?)\s*(.*)$`)
)

var abbreviations = map[string]bool{"vs": true, "cf": true, "approx": true, "incl": true, "resp": true}

// collapse joins text onto one line with single spaces.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// tidySignature puts a signature on one line, as if it had been written that way.
func tidySignature(sig string) string {
	sig = trailingComma.ReplaceAllString(sig, "\n$1")
	sig = afterOpen.ReplaceAllString(sig, "$1")
	sig = beforeClose.ReplaceAllString(sig, "$1")
	return collapse(sig)
}

// describe returns the description field of an index line: the doc's first sentence,
// then a deprecation note if the doc has one, within limit characters.
func describe(doc string, ticket *regexp.Regexp, limit int) string {
	rest, note, deprecated := deprecation(doc)
	text := field(firstSentence(rest, ticket))
	if !deprecated {
		if text == "" {
			return undocumented
		}
		return truncate(text, limit)
	}
	// The note is what an agent needs most, so the sentence gives way to it.
	tag := "DEPRECATED"
	if note = field(firstSentence(note, ticket)); note != "" {
		tag += ": " + truncate(note, limit/2)
	}
	if text == "" {
		return tag
	}
	return truncate(text, max(limit-len([]rune(tag))-1, 10)) + " " + tag
}

// deprecation splits a deprecation paragraph from a doc, in any of the usual forms:
// JSDoc's "@deprecated", Go's "Deprecated:" and Sphinx's ".. deprecated:: 2.1".
func deprecation(doc string) (rest, note string, found bool) {
	var keep, notes []string
	in := false
	for _, line := range strings.Split(doc, "\n") {
		if m := deprecatedLine.FindStringSubmatch(line); m != nil && !found {
			found, in = true, true
			notes = append(notes, m[1])
			continue
		}
		if in && strings.TrimSpace(line) != "" {
			notes = append(notes, line)
			continue
		}
		in = false
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n"), strings.Join(notes, "\n"), found
}

// firstSentence returns the first sentence of a doc comment on one line, without
// ticket references. It returns "" when the comment says nothing. ticket is the
// repo's own ticket pattern, or nil for the built-in one.
func firstSentence(doc string, ticket *regexp.Regexp) string {
	lines := firstParagraph(doc, ticket)
	text := stripTickets(strings.Join(lines, " "), ticket)
	code := codeSpans(text)
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		if code(m[0]) || (text[m[0]] == '.' && (isAbbreviation(text[:m[0]], text[m[1]:]) || isInnerEllipsis(text[:m[0]], text[m[1]:]))) {
			continue
		}
		return strings.TrimSpace(text[:m[1]])
	}
	// With no full stop, a line that starts a new phrase ends the first one.
	for i := 1; i < len(lines); i++ {
		if startsPhrase(lines[i-1], lines[i]) {
			return stripTickets(strings.Join(lines[:i], " "), ticket)
		}
	}
	return text
}

// codeSpans returns a test for whether an offset falls inside a `code span`, where
// punctuation does not end a sentence, unless it closes a span of words. A span opens and closes with runs of the same
// number of backticks, so “a`b“ is one span.
func codeSpans(text string) func(int) bool {
	var spans [][2]int
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(text) && text[i+n] == '`' {
			n++
		}
		fence := strings.Repeat("`", n)
		end := -1
		for j := i + n; j < len(text); {
			k := strings.Index(text[j:], fence)
			if k < 0 {
				break
			}
			k += j
			if (k+n == len(text) || text[k+n] != '`') && (k == 0 || text[k-1] != '`') {
				end = k
				break
			}
			j = k + 1
		}
		if end < 0 {
			i += n
			continue
		}
		spans = append(spans, [2]int{i + n, end})
		i = end + n
	}
	return func(at int) bool {
		for _, s := range spans {
			if at >= s[0] && at < s[1] {
				// `x.` still ends a sentence; ``??`` and `.` do not.
				last := at == s[1]-1 && strings.IndexFunc(text[s[0]:s[1]], isWordRune) >= 0
				return !last
			}
		}
		return false
	}
}

var (
	// "PROJ-123: Fixes it." and "PROJ-123 - Fixes it." at the start of a doc.
	leadingTicket = regexp.MustCompile(`^\(?([A-Z][A-Z0-9]+)-\d+\)?(?::|\s+[-—]\s|\s*$)\s*(?:[-—]\s*)?`)
	// "(PROJ-123)" or "(PROJ-1, PROJ-2)" anywhere.
	inlineTickets = regexp.MustCompile(`\(\s*([A-Z][A-Z0-9]+)-\d+(?:\s*,\s*[A-Z][A-Z0-9]+-\d+)*\s*\):?`)
	spaceBefore   = regexp.MustCompile(`\s+([.,;:!?)])`)
	// "( )" left where a ticket was; "toast()" is a call and stays.
	emptyParens = regexp.MustCompile(`(^|\s)\(\s*\)`)
)

// Prefixes of standards and algorithms, so that "UTF-8" and "(SHA-256)" are kept.
var notTickets = map[string]bool{
	"UTF": true, "SHA": true, "ISO": true, "RFC": true, "CVE": true, "MD": true, "AES": true, "RSA": true,
	"IPV": true, "HTTP": true, "TLS": true, "SSL": true, "PEP": true, "ECMA": true, "IEEE": true,
	"BASE": true, "CRC": true, "UUID": true, "ES": true, "X": true,
}

// stripTickets removes ticket references, which tell a reader nothing about what the
// code does. A repo's own pattern replaces the built-in one.
func stripTickets(text string, ticket *regexp.Regexp) string {
	if ticket != nil {
		text = ticket.ReplaceAllString(text, " ")
	} else {
		drop := func(re *regexp.Regexp) {
			text = re.ReplaceAllStringFunc(text, func(m string) string {
				if notTickets[re.FindStringSubmatch(m)[1]] {
					return m
				}
				return " "
			})
		}
		drop(leadingTicket)
		drop(inlineTickets)
	}
	text = emptyParens.ReplaceAllString(text, "$1")
	return strings.TrimSpace(spaceBefore.ReplaceAllString(collapse(text), "$1"))
}

// firstParagraph returns the first run of lines that contain words, each on one line.
// Blank lines, dividers such as "-----" and list items separate paragraphs. A leading
// line that holds only a ticket reference is skipped, and so is one that holds only a
// URL when text follows it.
func firstParagraph(doc string, ticket *regexp.Regexp) []string {
	var lines []string
	url := ""
	for _, line := range strings.Split(doc, "\n") {
		line = collapse(line)
		words := strings.IndexFunc(line, isWordRune) >= 0
		switch {
		case len(lines) == 0 && words && stripTickets(line, ticket) == "":
		case len(lines) == 0 && url == "" && bareURL.MatchString(line):
			url = line
		case !words || (len(lines) > 0 && listItem.MatchString(line)):
			if len(lines) > 0 {
				return lines
			}
		default:
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 && url != "" {
		return []string{url}
	}
	return lines
}

// startsPhrase reports whether next starts a phrase of its own rather than carrying on
// prev, as in "Safe editor extensions" followed by "Exported under both names".
func startsPhrase(prev, next string) bool {
	// A plain capitalised word, not a name such as AnimationController or Legendre-Gauss.
	if !plainCapital.MatchString(next) || strings.IndexAny(prev[len(prev)-1:], ".!?,;:([{-—&/") >= 0 {
		return false
	}
	words := strings.Fields(strings.ToLower(prev))
	return !runsOn[words[len(words)-1]]
}

// Words that leave a phrase unfinished, so a capital on the next line is a name.
var runsOn = map[string]bool{
	"a": true, "an": true, "the": true, "to": true, "of": true, "in": true, "on": true, "at": true,
	"for": true, "from": true, "with": true, "by": true, "as": true, "and": true, "or": true,
	"nor": true, "but": true, "that": true, "which": true, "is": true, "are": true, "be": true,
	"into": true, "via": true, "using": true, "than": true, "its": true, "their": true, "your": true,
	"our": true, "this": true, "these": true, "if": true, "when": true, "e.g": true, "i.e": true,
}

// isInnerEllipsis reports whether the dots between before and after are an ellipsis
// inside a sentence, as in `"Loading..." over the page`.
func isInnerEllipsis(before, after string) bool {
	return strings.HasSuffix(before, "..") && after != "" && unicode.IsLower([]rune(after)[0])
}

// isWordRune reports whether a character can be part of a word.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// isAbbreviation reports whether the full stop between before and after belongs to an
// abbreviation and does not end a sentence.
func isAbbreviation(before, after string) bool {
	word := before[strings.LastIndexAny(before, " (")+1:]
	lower := strings.ToLower(word)
	if lower == "etc" {
		return after != "" && !unicode.IsUpper([]rune(after)[0])
	}
	return abbreviations[lower] || initials.MatchString(word)
}

// separator joins the fields of an index line.
const separator = " · "

// field makes text safe to place between separators, so a line always has three.
func field(text string) string {
	return strings.ReplaceAll(text, separator, " - ")
}

// truncate shortens s to at most limit characters, ending it with "…" when cut.
func truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimRightFunc(string(runes[:limit-1]), unicode.IsSpace) + "…"
}
