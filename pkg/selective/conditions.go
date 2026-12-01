package selective

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	gabs "github.com/Jeffail/gabs/v2"
)

const (
	runKey     = "run"
	skipKey    = "skip"
	filtersKey = "filters"
	whenKey    = "when"
	literalOn  = "true"
	literalOff = "false"
)

// whenValue returns a block's run or skip condition as a string. spc compile
// reduces fully resolved conditions to the literals "true" and "false";
// YAML booleans are treated the same way.
func whenValue(block *gabs.Container, key string) (string, bool) {
	if !block.Exists(key) {
		return "", false
	}

	switch value := block.Search(key, whenKey).Data().(type) {
	case bool:
		return strconv.FormatBool(value), true
	case string:
		return value, true
	default:
		return "", true
	}
}

// wouldSkip reports whether the compiled conditions skip the block for sure:
// run.when is "false" or skip.when is "true".
func wouldSkip(block *gabs.Container) bool {
	run, hasRun := whenValue(block, runKey)
	skip, hasSkip := whenValue(block, skipKey)

	return (hasRun && run == literalOff) || (hasSkip && skip == literalOn)
}

// unresolvedCondition returns the first run, skip or filters setting whose
// outcome is only known at runtime, e.g. "branch = 'main'".
func unresolvedCondition(block *gabs.Container) (string, bool) {
	for _, key := range []string{runKey, skipKey} {
		value, present := whenValue(block, key)
		if present && value != literalOn && value != literalOff {
			return fmt.Sprintf("%s.when: %q", key, value), true
		}
	}

	if block.Exists(filtersKey) {
		return "filters", true
	}

	return "", false
}

// describeCondition shows the run, skip or filters setting a block still has,
// e.g. `run.when "false"`, or returns an empty string when it has none.
func describeCondition(block *gabs.Container) string {
	for _, key := range []string{runKey, skipKey} {
		if value, present := whenValue(block, key); present {
			return fmt.Sprintf("%s.when %q", key, value)
		}
	}

	if block.Exists(filtersKey) {
		return filtersKey
	}

	return ""
}

// expectation says what a kept block's remaining conditions will do.
func expectation(block *gabs.Container) string {
	if wouldSkip(block) {
		return ExpectSkipped
	}

	if _, unresolved := unresolvedCondition(block); unresolved {
		return ExpectRuntime
	}

	return ExpectRuns
}

// compileGlob turns an include pattern into a regexp: `*` matches any run of
// characters, `?` exactly one, and everything else matches itself. The whole
// name must match, case-sensitively.
func compileGlob(pattern string) *regexp.Regexp {
	var expr strings.Builder

	expr.WriteString(`(?s)^`)

	for _, r := range pattern {
		switch r {
		case '*':
			expr.WriteString(`.*`)
		case '?':
			expr.WriteString(`.`)
		default:
			expr.WriteString(regexp.QuoteMeta(string(r)))
		}
	}

	expr.WriteString(`$`)

	return regexp.MustCompile(expr.String())
}

// suggestion returns ` (did you mean "X"?)` for the closest candidate, or an
// empty string when nothing is close.
func suggestion(name string, candidates []string) string {
	const minDistance = 2
	const lengthDivisor = 3

	limit := utf8.RuneCountInString(name) / lengthDivisor
	if limit < minDistance {
		limit = minDistance
	}

	best, bestDistance := "", limit+1

	for _, candidate := range candidates {
		d := distance(strings.ToLower(name), strings.ToLower(candidate))
		if d < bestDistance {
			best, bestDistance = candidate, d
		}
	}

	if best == "" {
		return ""
	}

	return fmt.Sprintf(" (did you mean %q?)", best)
}

// distance is the Levenshtein distance between a and b, in runes.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	previous := make([]int, len(rb)+1)
	current := make([]int, len(rb)+1)

	for j := range previous {
		previous[j] = j
	}

	for i := 1; i <= len(ra); i++ {
		current[0] = i

		for j := 1; j <= len(rb); j++ {
			current[j] = minOf(previous[j]+1, current[j-1]+1, previous[j-1]+substitutionCost(ra[i-1], rb[j-1]))
		}

		previous, current = current, previous
	}

	return previous[len(rb)]
}

func substitutionCost(a, b rune) int {
	if a == b {
		return 0
	}

	return 1
}

func minOf(first int, rest ...int) int {
	result := first
	for _, value := range rest {
		if value < result {
			result = value
		}
	}

	return result
}
