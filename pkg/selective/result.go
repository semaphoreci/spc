package selective

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Roles of kept blocks. Target blocks and forced blocks always run; included
// and setup blocks keep their compiled conditions.
const (
	RoleTarget         = "target"
	RoleIncluded       = "included"
	RoleForcedIncluded = "included, forced to run"
	RoleSetup          = "setup"
	RoleForcedSetup    = "setup, forced to run"
)

// What a kept block is expected to do.
const (
	ExpectRuns    = "runs"
	ExpectSkipped = "skipped by its own condition"
	ExpectRuntime = "decided at runtime"
)

// maxSummaryValue caps how much of an injected value the summary prints.
const maxSummaryValue = 200

// Result describes what Apply changed. Summary renders it for the job log.
type Result struct {
	// Applied is false when the selection is for another pipeline file and
	// the pipeline was left unchanged; NotAppliedReason says why.
	Applied          bool
	NotAppliedReason string

	PipelineName      string
	TotalBlocks       int
	SkippedBlocks     int
	Kept              []KeptBlock
	Targets           []TargetChange
	PromotionsRemoved int
	Warnings          []string
}

// KeptBlock is a block that always runs, or keeps its compiled conditions.
// Condition is the run, skip or filters setting it kept, if any, and Expect
// says what that condition does.
type KeptBlock struct {
	Name      string
	Role      string
	Jobs      []string
	Condition string
	Expect    string
}

// TargetChange records what happened to one target job.
type TargetChange struct {
	Block string
	Job   string
	Mode  string

	// Set in mode "selected".
	EnvVar string
	Format string
	Tests  int
	Value  string

	// ParallelismBefore is the job's original value (nil if unset);
	// ParallelismAfter is nil when parallelism was removed.
	ParallelismBefore interface{}
	ParallelismAfter  *int
}

// Summary returns the short text that `spc selective apply` prints to stdout.
func (r *Result) Summary() string {
	var out strings.Builder

	if !r.Applied {
		out.WriteString("Selective run: " + r.NotAppliedReason + "\n")

		return out.String()
	}

	fmt.Fprintf(&out, "Selective run: %q\n", r.PipelineName)
	fmt.Fprintf(&out, "Kept %d of %d blocks (%s); %d other blocks skipped (run.when \"false\").\n",
		len(r.Kept), r.TotalBlocks, r.describeExpectations(), r.SkippedBlocks)

	for _, block := range r.Kept {
		fmt.Fprintf(&out, "  [%s] %s (jobs: %s)%s\n",
			block.Role, block.Name, strings.Join(block.Jobs, ", "), block.describeCondition())
	}

	r.writeTargets(&out)

	fmt.Fprintf(&out, "Promotions removed: %d. auto_cancel: running when \"true\".\n", r.PromotionsRemoved)

	for _, warning := range r.Warnings {
		fmt.Fprintf(&out, "Warning: %s\n", warning)
	}

	return out.String()
}

// describeExpectations counts kept blocks by what they are expected to do,
// e.g. "6 run, 43 skipped by their own condition".
func (r *Result) describeExpectations() string {
	counts := map[string]int{}
	for _, block := range r.Kept {
		counts[block.Expect]++
	}

	parts := []string{fmt.Sprintf("%d run", counts[ExpectRuns])}

	if counts[ExpectSkipped] > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped by their own condition", counts[ExpectSkipped]))
	}

	if counts[ExpectRuntime] > 0 {
		parts = append(parts, fmt.Sprintf("%d decided at runtime", counts[ExpectRuntime]))
	}

	return strings.Join(parts, ", ")
}

func (k KeptBlock) describeCondition() string {
	if k.Condition == "" {
		return ""
	}

	return "; keeps " + k.Condition
}

func (r *Result) writeTargets(out *strings.Builder) {
	if len(r.Targets) == 0 {
		out.WriteString("Target jobs: none, only include rules. No env vars injected.\n")

		return
	}

	out.WriteString("Target jobs:\n")

	for _, target := range r.Targets {
		fmt.Fprintf(out, "  %s / %s: %s; %s\n",
			target.Block, target.Job, target.describeTests(), target.describeParallelism())
	}
}

func (t TargetChange) describeTests() string {
	if t.Mode != ModeSelected {
		return "whole job"
	}

	noun := "tests"
	if t.Tests == 1 {
		noun = "test"
	}

	return fmt.Sprintf("%s = %s (%d %s, %s)", t.EnvVar, truncate(t.Value), t.Tests, noun, t.Format)
}

func (t TargetChange) describeParallelism() string {
	switch {
	case t.ParallelismAfter != nil:
		return fmt.Sprintf("parallelism %d (was %s)", *t.ParallelismAfter, describeValue(t.ParallelismBefore))
	case t.ParallelismBefore != nil:
		return fmt.Sprintf("parallelism removed (was %v)", t.ParallelismBefore)
	default:
		return "no parallelism"
	}
}

func describeValue(value interface{}) string {
	if value == nil {
		return "unset"
	}

	return fmt.Sprint(value)
}

// truncate shortens long values and shows newlines as \n, so each target stays
// on one line of the log.
func truncate(value string) string {
	value = strings.ReplaceAll(value, "\n", `\n`)

	if utf8.RuneCountInString(value) <= maxSummaryValue {
		return value
	}

	runes := []rune(value)

	return fmt.Sprintf("%s... (%d more characters)", string(runes[:maxSummaryValue]), len(runes)-maxSummaryValue)
}
