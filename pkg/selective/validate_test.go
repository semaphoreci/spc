package selective

import (
	"errors"
	"strings"
	"testing"

	"github.com/semaphoreci/spc/pkg/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const duplicateNamesPipeline = `
version: v1.0
name: Duplicates
agent:
  machine:
    type: e1-standard-2
blocks:
  - name: Test
    task:
      jobs:
        - name: Unit
          commands: [make unit]
        - name: Unit
          commands: [make unit]
  - name: Test
    task:
      jobs:
        - name: Lint
          commands: [make lint]
  - name: Other
    task:
      jobs:
        - name: Unit
          commands: [make unit]
        - name: Unit
          commands: [make unit]
`

const noBlocksPipeline = `
version: v1.0
name: Empty
agent:
  machine:
    type: e1-standard-2
blocks: []
`

type failureCase struct {
	name      string
	pipeline  string // inline YAML; the monorepo fixture when empty
	selection string
	want      []string
}

func pplQA(extra string) string {
	return `{"v":1,"targets":[{"block":"Ppl: QA","job":"Test","mode":"selected","env":"TEST_FILE",` + extra + `}]}`
}

var failureCases = []failureCase{
	// Agent contract case 6.
	{
		name:      "unknown block",
		selection: `{"v":1,"targets":[{"block":"Ppl: QAA","job":"Test","mode":"whole_job"}]}`,
		want: []string{
			`targets[0] (Ppl: QAA / Test): block "Ppl: QAA" is not in the pipeline (did you mean "Ppl: QA"?)`,
		},
	},
	{
		name:      "unknown job",
		selection: `{"v":1,"targets":[{"block":"Ppl: QA","job":"Tests","mode":"whole_job"}]}`,
		want:      []string{`job "Tests" is not in block "Ppl: QA"; its jobs are: "Credo", "Test"`},
	},
	{
		name:      "missing with_jobs entry",
		selection: pplQA(`"tests":["a_test.exs"],"with_jobs":["Credo","Lint"]`),
		want:      []string{`with_jobs entry "Lint" is not a job in block "Ppl: QA"`},
	},
	{
		name:      "include job matches nothing",
		selection: `{"v":1,"targets":[],"include":[{"block":"*: QA","job":"Nope"}]}`,
		want:      []string{`include[0] {block: "*: QA", job: "Nope"} matches nothing in the pipeline`},
	},
	{
		name:      "include block matches nothing",
		selection: `{"v":1,"targets":[],"include":[{"block":"ppl: qa"}]}`,
		want:      []string{`include[0] {block: "ppl: qa"} matches nothing in the pipeline`},
	},
	{name: "dollar in test", selection: pplQA(`"tests":["a$(id)"]`), want: []string{`tests[0] "a$(id)" contains '$'`}},
	{name: "backtick in test", selection: pplQA("\"tests\":[\"a`id`\"]"), want: []string{"contains '`'"}},
	{name: "semicolon in test", selection: pplQA(`"tests":["a;id"]`), want: []string{`contains ';'`}},
	{name: "pipe in test", selection: pplQA(`"tests":["a|id"]`), want: []string{`contains '|'`}},
	{name: "ampersand in test", selection: pplQA(`"tests":["a&id"]`), want: []string{`contains '&'`}},
	{name: "single quote in test", selection: pplQA(`"tests":["a'b"]`), want: []string{`contains '\''`}},
	{name: "double quote in test", selection: pplQA(`"tests":["a\"b"]`), want: []string{`contains '"'`}},
	{name: "backslash in test", selection: pplQA(`"tests":["a\\b"]`), want: []string{`contains '\\'`}},
	{name: "newline in test", selection: pplQA(`"tests":["a\nb"]`), want: []string{`contains '\n'`}},
	{name: "carriage return in test", selection: pplQA(`"tests":["a\rb"]`), want: []string{`contains '\r'`}},
	{name: "empty test entry", selection: pplQA(`"tests":["a_test.exs",""]`), want: []string{`tests[1] "" is empty`}},
	{
		name:      "version 2",
		selection: `{"v":2,"targets":[]}`,
		want:      []string{`unsupported selection version "v": 2; this spc supports "v": 1`},
	},
	{
		name:      "version as string",
		selection: `{"v":"1","targets":[]}`,
		want:      []string{`unsupported selection version "v": "1"`},
	},
	{name: "version missing", selection: `{"targets":[]}`, want: []string{`selection has no version`}},
	{name: "empty selection", selection: "  ", want: []string{"selection is empty"}},
	{name: "not JSON", selection: `v=1`, want: []string{"selection is not a JSON object"}},
	{name: "JSON array", selection: `[1]`, want: []string{"selection is not a JSON object"}},
	{
		name:      "wrong field type",
		selection: pplQA(`"tests":"a_test.exs"`),
		want:      []string{"does not match the v1 format"},
	},
	{name: "nothing selected", selection: `{"v":1,"targets":[]}`, want: []string{"no targets and no include rules"}},
	{
		name:      "invalid mode",
		selection: `{"v":1,"targets":[{"block":"Ppl: QA","job":"Test","mode":"all"}]}`,
		want:      []string{`mode must be "selected" or "whole_job", got "all"`},
	},
	{
		name:      "selected without tests or env",
		selection: `{"v":1,"targets":[{"block":"Ppl: QA","job":"Test","mode":"selected"}]}`,
		want:      []string{`mode "selected" needs a non-empty tests list`, `mode "selected" needs env`},
	},
	{
		name:      "invalid env name",
		selection: pplQA(`"tests":["a"],"env":"TEST-FILE"`),
		want:      []string{`env "TEST-FILE" is not a valid`},
	},
	{
		name:      "invalid format",
		selection: pplQA(`"tests":["a"],"format":"json"`),
		want:      []string{`format must be one of`},
	},
	{
		name:      "parallelism zero",
		selection: pplQA(`"tests":["a"],"parallelism":0`),
		want:      []string{`parallelism must be 1 or more`},
	},
	{
		name: "parallelism on a matrix job",
		selection: `{"v":1,"targets":[{"block":"Feature Provider: QA","job":"Erlang 24",` +
			`"mode":"whole_job","parallelism":2}]}`,
		want: []string{`the job uses matrix, so parallelism can't be set`},
	},
	{
		name: "duplicate targets",
		selection: `{"v":1,"targets":[{"block":"Ppl: QA","job":"Test","mode":"whole_job"},` +
			`{"block":"Ppl: QA","job":"Test","mode":"whole_job"}]}`,
		want: []string{`targets[1] (Ppl: QA / Test): same block and job as targets[0]`},
	},
	{
		name: "every problem is reported",
		selection: `{"v":1,"targets":[{"block":"Nope","job":"Test","mode":"whole_job"},` +
			`{"block":"Ppl: QA","job":"Test","mode":"selected","tests":["a;b"],"env":"TEST_FILE"}],` +
			`"include":[{"block":"Nope*"}]}`,
		want: []string{`block "Nope" is not in the pipeline`, `contains ';'`, `include[0] {block: "Nope*"}`},
	},
	{
		name:      "block name not unique",
		pipeline:  duplicateNamesPipeline,
		selection: `{"v":1,"targets":[{"block":"Test","job":"Lint","mode":"whole_job"}]}`,
		want:      []string{`block name "Test" is not unique (2 blocks have it)`},
	},
	{
		name:      "job name not unique",
		pipeline:  duplicateNamesPipeline,
		selection: `{"v":1,"targets":[{"block":"Other","job":"Unit","mode":"whole_job"}]}`,
		want:      []string{`job name "Unit" is not unique in block "Other" (2 jobs have it)`},
	},
	{
		name:      "pipeline without blocks",
		pipeline:  noBlocksPipeline,
		selection: `{"v":1,"targets":[],"include":[{"block":"*"}]}`,
		want:      []string{"the pipeline has no blocks"},
	},
}

// Each failure leaves the pipeline exactly as it was.
func TestApplyRejectsInvalidSelections(t *testing.T) {
	for _, tc := range failureCases {
		t.Run(tc.name, func(t *testing.T) {
			ppl := loadFailureCasePipeline(t, tc.pipeline)
			before, err := ppl.ToYAML()
			require.NoError(t, err)

			err = parseAndApply(ppl, tc.selection)
			require.Error(t, err)

			for _, want := range tc.want {
				assert.Contains(t, err.Error(), want)
			}

			after, err := ppl.ToYAML()
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after))
		})
	}
}

func TestValidationErrorListsProblems(t *testing.T) {
	ppl := loadFailureCasePipeline(t, "")
	err := parseAndApply(ppl, `{"v":1,"targets":[{"block":"A","job":"B","mode":"x"}]}`)

	var validationErr *ValidationError
	require.True(t, errors.As(err, &validationErr))
	assert.Equal(t, []string{
		`targets[0] (A / B): mode must be "selected" or "whole_job", got "x"`,
		`targets[0] (A / B): block "A" is not in the pipeline`,
	}, validationErr.Problems)
	assert.Equal(t, "invalid selection:\n  - "+strings.Join(validationErr.Problems, "\n  - "), err.Error())
}

func loadFailureCasePipeline(t *testing.T, inline string) *pipelines.Pipeline {
	t.Helper()

	if inline == "" {
		ppl, err := pipelines.LoadFromFile(fixturesDir + "/" + monorepo)
		require.NoError(t, err)

		return ppl
	}

	ppl, err := pipelines.LoadFromYAML([]byte(inline))
	require.NoError(t, err)

	return ppl
}

func parseAndApply(ppl *pipelines.Pipeline, selection string) error {
	sel, err := ParseSelection([]byte(selection))
	if err != nil {
		return err
	}

	_, err = Apply(ppl, sel)

	return err
}
