package selective

import (
	"fmt"
	"regexp"
	"strings"
)

// unsafeTestChars are rejected in test entries: test lists end up in env vars
// that shells and tools like make expand. Control characters (newline included)
// are rejected too.
const unsafeTestChars = "$`;|&'\"\\"

const asciiDelete = 0x7f

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var formats = []string{FormatSpace, FormatNewline, FormatComma, FormatRegex}

// ValidationError lists every problem found in a selection. Nothing is
// changed when it is returned.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid selection:\n  - " + strings.Join(e.Problems, "\n  - ")
}

type problems struct {
	list []string
}

func (p *problems) add(format string, args ...interface{}) {
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (p *problems) err() error {
	if len(p.list) == 0 {
		return nil
	}

	return &ValidationError{Problems: p.list}
}

// checkSelection runs the checks that don't need the pipeline.
func checkSelection(sel *Selection, probs *problems) {
	if len(sel.Targets) == 0 && len(sel.Include) == 0 {
		probs.add("selection has no targets and no include rules; add at least one")
	}

	seen := map[string]int{}

	for i, target := range sel.Targets {
		where := targetLabel(i, target)
		checkTarget(where, target, probs)

		key := target.Block + "\x00" + target.Job
		if first, ok := seen[key]; ok {
			probs.add("%s: same block and job as targets[%d]; merge them into one target", where, first)
		}

		seen[key] = i
	}
}

func checkTarget(where string, target Target, probs *problems) {
	if target.Parallelism != nil && *target.Parallelism < 1 {
		probs.add("%s: parallelism must be 1 or more, got %d", where, *target.Parallelism)
	}

	switch target.Mode {
	case ModeSelected:
		checkSelectedTarget(where, target, probs)
	case ModeWholeJob:
		// tests, env and format don't apply to a whole job and are ignored.
	default:
		probs.add("%s: mode must be %q or %q, got %q", where, ModeSelected, ModeWholeJob, target.Mode)
	}
}

func checkSelectedTarget(where string, target Target, probs *problems) {
	if len(target.Tests) == 0 {
		probs.add("%s: mode %q needs a non-empty tests list", where, ModeSelected)
	}

	if target.Env == "" {
		probs.add("%s: mode %q needs env, the env var the job reads the tests from", where, ModeSelected)
	} else if !envNamePattern.MatchString(target.Env) {
		probs.add("%s: env %q is not a valid environment variable name", where, target.Env)
	}

	if !contains(formats, target.Format) {
		probs.add("%s: format must be one of %s, got %q", where, strings.Join(formats, ", "), target.Format)
	}

	for j, test := range target.Tests {
		if reason := unsafeTestReason(test); reason != "" {
			probs.add("%s: tests[%d] %q %s", where, j, test, reason)
		}
	}
}

func unsafeTestReason(test string) string {
	if test == "" {
		return "is empty"
	}

	for _, r := range test {
		if strings.ContainsRune(unsafeTestChars, r) || r < ' ' || r == asciiDelete {
			return fmt.Sprintf("contains %q, which is not allowed in test entries", r)
		}
	}

	return ""
}

func targetLabel(i int, target Target) string {
	return fmt.Sprintf("targets[%d] (%s / %s)", i, target.Block, target.Job)
}
