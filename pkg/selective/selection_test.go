package selective

import (
	"testing"

	"github.com/semaphoreci/spc/pkg/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSelectionDefaults(t *testing.T) {
	sel, err := ParseSelection([]byte(`{"v":1,"targets":[{"block":"B","job":"J","mode":"selected"}]}`))
	require.NoError(t, err)

	assert.Equal(t, 1, sel.V)
	assert.Equal(t, "selective", sel.Label)
	assert.Equal(t, "semaphore.yml", sel.PipelineFile)
	assert.Equal(t, FormatSpace, sel.Targets[0].Format)
	assert.Nil(t, sel.Targets[0].Parallelism)
	assert.Empty(t, sel.notes)
}

func TestParseSelectionKeepsGivenValues(t *testing.T) {
	sel, err := ParseSelection([]byte(`{"v":1,"label":"x","pipeline_file":"ci.yml",` +
		`"targets":[{"block":"B","job":"J","mode":"selected","format":"regex","parallelism":3}],` +
		`"include":[{"block":"*","job":"Lint"}]}`))
	require.NoError(t, err)

	assert.Equal(t, "x", sel.Label)
	assert.Equal(t, "ci.yml", sel.PipelineFile)
	assert.Equal(t, FormatRegex, sel.Targets[0].Format)
	assert.Equal(t, []int{3}, []int{*sel.Targets[0].Parallelism})
	assert.Equal(t, []IncludeRule{{Block: "*", Job: "Lint"}}, sel.Include)
}

func TestParseSelectionReportsUnknownFields(t *testing.T) {
	sel, err := ParseSelection([]byte(`{"v":1,"extra":true,` +
		`"targets":[{"block":"B","job":"J","mode":"whole_job","withJobs":["x"],"zeta":1}],` +
		`"include":[{"block":"*","jobs":"Lint"}]}`))
	require.NoError(t, err)

	assert.Equal(t, []string{
		`unknown selection field "extra" was ignored`,
		`unknown selection field "targets[0].withJobs" was ignored`,
		`unknown selection field "targets[0].zeta" was ignored`,
		`unknown selection field "include[0].jobs" was ignored`,
	}, sel.notes)
}

func TestAppliesTo(t *testing.T) {
	sel := &Selection{PipelineFile: ".semaphore/semaphore.yml"}

	assert.True(t, sel.AppliesTo("semaphore.yml"))
	assert.True(t, sel.AppliesTo("/home/runner/repo/.semaphore/semaphore.yml"))
	assert.False(t, sel.AppliesTo(".semaphore/deploy.yml"))
}

func TestFormatTests(t *testing.T) {
	tests := []string{"a/b_test.exs", "c/d_test.exs:42", "e.f[1]+"}

	cases := map[string]string{
		FormatSpace:   "a/b_test.exs c/d_test.exs:42 e.f[1]+",
		FormatNewline: "a/b_test.exs\nc/d_test.exs:42\ne.f[1]+",
		FormatComma:   "a/b_test.exs,c/d_test.exs:42,e.f[1]+",
		FormatRegex:   `^(a/b_test\.exs|c/d_test\.exs:42|e\.f\[1\]\+)$`,
	}

	for format, want := range cases {
		assert.Equal(t, want, formatTests(tests, format), format)
	}
}

func TestCompileGlob(t *testing.T) {
	const qaBlocks = "*: QA"

	cases := []struct {
		pattern string
		name    string
		match   bool
	}{
		{qaBlocks, "Ppl: QA", true},
		{qaBlocks, "Blocks: Integration QA", false},
		{qaBlocks, "Feature Provider: QA (Elixir 1.11)", false},
		{qaBlocks, "ppl: qa", false},
		{"Ppl: ?A", "Ppl: QA", true},
		{"Ppl: ?A", "Ppl: QQA", false},
		{"a.b", "axb", false},
		{"a.b", "a.b", true},
		{"[x]", "[x]", true},
		{"[x]", "x", false},
		{"*", "", true},
		{"Ü?", "Üñ", true},
	}

	for _, tc := range cases {
		assert.Equal(t, tc.match, compileGlob(tc.pattern).MatchString(tc.name), "%q ~ %q", tc.pattern, tc.name)
	}
}

func TestSuggestion(t *testing.T) {
	names := []string{"Ppl: QA", "Ppl: Integration QA", "Front: QA"}

	assert.Equal(t, ` (did you mean "Ppl: QA"?)`, suggestion("ppl: qa", names))
	assert.Equal(t, ` (did you mean "Front: QA"?)`, suggestion("Fornt: QA", names))
	assert.Equal(t, "", suggestion("Something else", names))
}

// A selected block keeps the YAML boolean `false` semantics of "false".
func TestBooleanConditionsForceAncestors(t *testing.T) {
	ppl, err := pipelines.LoadFromYAML([]byte(`
version: v1.0
agent:
  machine:
    type: e1-standard-2
blocks:
  - name: Setup
    run:
      when: false
    task:
      jobs:
        - name: Build
          commands: [make]
  - name: Test
    skip:
      when: true
    task:
      jobs:
        - name: Unit
          commands: [make test]
`))
	require.NoError(t, err)

	sel, err := ParseSelection([]byte(`{"v":1,"targets":[{"block":"Test","job":"Unit","mode":"whole_job"}]}`))
	require.NoError(t, err)

	result, err := Apply(ppl, sel)
	require.NoError(t, err)

	assert.Equal(t, []KeptBlock{
		{Name: "Setup", Role: RoleForcedSetup, Jobs: []string{"Build"}, Expect: ExpectRuns},
		{Name: "Test", Role: RoleTarget, Jobs: []string{"Unit"}, Expect: ExpectRuns},
	}, result.Kept)
	assert.Equal(t, "[selective]", result.PipelineName)
}
