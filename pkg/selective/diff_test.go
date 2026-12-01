package selective

import (
	"fmt"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

const diffContext = 2

// unifiedDiff renders a unified diff for the golden files. Unlike
// difflib.GetUnifiedDiffString, it turns off the "auto junk" heuristic, which
// misaligns the many repeated lines of a large pipeline and makes hunks hard
// to read.
func unifiedDiff(before []byte, after []byte) string {
	a := difflib.SplitLines(string(before))
	b := difflib.SplitLines(string(after))
	matcher := difflib.NewMatcherWithJunk(a, b, false, nil)

	var out strings.Builder

	out.WriteString("--- compiled\n+++ selective\n")

	for _, group := range matcher.GetGroupedOpCodes(diffContext) {
		writeHunk(&out, group, a, b)
	}

	return out.String()
}

func writeHunk(out *strings.Builder, group []difflib.OpCode, a []string, b []string) {
	first, last := group[0], group[len(group)-1]
	fmt.Fprintf(out, "@@ -%s +%s @@\n", hunkRange(first.I1, last.I2), hunkRange(first.J1, last.J2))

	for _, op := range group {
		if op.Tag == 'e' {
			writeLines(out, " ", a[op.I1:op.I2])

			continue
		}

		writeLines(out, "-", a[op.I1:op.I2])
		writeLines(out, "+", b[op.J1:op.J2])
	}
}

func writeLines(out *strings.Builder, prefix string, lines []string) {
	for _, line := range lines {
		out.WriteString(prefix + line)
	}
}

// hunkRange formats a 0-based [start, stop) range the way unified diffs do.
func hunkRange(start, stop int) string {
	length := stop - start
	if length == 0 {
		return fmt.Sprintf("%d,0", start)
	}

	return fmt.Sprintf("%d,%d", start+1, length)
}
