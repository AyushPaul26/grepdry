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

// firstSentence returns the first sentence of a doc comment on one line, without
// ticket references. It returns "" when the comment says nothing. ticket is the
// repo's own ticket pattern, or nil for the built-in one.
func firstSentence(doc string, ticket *regexp.Regexp) string {
	text := stripTickets(firstParagraph(doc), ticket)
	code := codeSpans(text)
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		if code(m[0]) || (text[m[0]] == '.' && isAbbreviation(text[:m[0]], text[m[1]:])) {
			continue
		}
		return strings.TrimSpace(text[:m[1]])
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
	emptyParens   = regexp.MustCompile(`\(\s*\)`)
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
	text = emptyParens.ReplaceAllString(text, "")
	return strings.TrimSpace(spaceBefore.ReplaceAllString(collapse(text), "$1"))
}

// firstParagraph returns the first run of lines that contain words. Blank lines and
// dividers such as "-----" separate paragraphs.
func firstParagraph(doc string) string {
	var lines []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.IndexFunc(line, isWordRune) >= 0 {
			lines = append(lines, line)
		} else if len(lines) > 0 {
			break
		}
	}
	return collapse(strings.Join(lines, " "))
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
