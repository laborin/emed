package search

import (
	"regexp"
	"testing"
)

func TestReplaceInLine(t *testing.T) {
	tests := []struct {
		name, line, pattern, replacement string
		literal                          bool
		want                             string
		wantCount                        int
	}{
		{"replacement contains the pattern", "foo foo", "foo", "foobar", false, "foobar foobar", 2},
		{"literal contains the pattern", "foo foo", "foo", "foobar", true, "foobar foobar", 2},
		{"groups", "a=1 b=2", `(\w)=(\d)`, "$2=$1", false, "1=a 2=b", 2},
		{"literal dollar", "cost", "cost", "$1", true, "$1", 1},
		{"different length", "ñ foo ñ foo", "foo", "x", true, "ñ x ñ x", 2},
		{"no match", "nothing", "foo", "bar", false, "nothing", 0},
		{"empty replacement", "foo-foo", "foo", "", false, "-", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := ReplaceInLine(tt.line, regexp.MustCompile(tt.pattern), tt.replacement, tt.literal)
			if got != tt.want || count != tt.wantCount {
				t.Errorf("got %q (%d), want %q (%d)", got, count, tt.want, tt.wantCount)
			}
		})
	}
}
