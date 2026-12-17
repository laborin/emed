package search

import "regexp"

// ReplaceInLine replaces every match of regex in line in a single pass, so
// the replaced text is never searched again. With literal set the replacement
// is plain text, otherwise it can use groups like $1. It returns the new line
// and the number of replacements.
func ReplaceInLine(line string, regex *regexp.Regexp, replacement string, literal bool) (string, int) {
	count := len(regex.FindAllStringIndex(line, -1))
	if count == 0 {
		return line, 0
	}
	if literal {
		return regex.ReplaceAllLiteralString(line, replacement), count
	}
	return regex.ReplaceAllString(line, replacement), count
}
