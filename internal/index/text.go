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

// firstSentence returns the first sentence of a doc comment on one line, without a
// leading ticket reference. It returns "" when the comment says nothing.
func firstSentence(doc string, ticket *regexp.Regexp) string {
	text := ticket.ReplaceAllString(firstParagraph(doc), "")
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		if text[m[0]] == '.' && isAbbreviation(text[:m[0]], text[m[1]:]) {
			continue
		}
		return strings.TrimSpace(text[:m[1]])
	}
	return text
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

// truncate shortens s to at most limit characters, ending it with "…" when cut.
func truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return strings.TrimRightFunc(string(runes[:limit-1]), unicode.IsSpace) + "…"
}
