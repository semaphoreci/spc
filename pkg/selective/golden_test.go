package selective

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/semaphoreci/spc/pkg/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regenerate the golden files with: go test ./pkg/selective -run Golden -update
var update = flag.Bool("update", false, "rewrite the golden files in test/fixtures/selective/golden")

const (
	fixturesDir   = "../../test/fixtures/selective"
	monorepo      = "semaphore_compiled.yml"
	sequential    = "sequential.yml"
	dag           = "dag.yml"
	goldenFileExt = ".golden"
)

type goldenCase struct {
	name      string
	fixture   string
	selection string
	schema    func(*testing.T) *jsonschema.Schema
}

// Each golden file holds the selection, the stdout summary, and the unified
// diff between the compiled input and the output.
var goldenCases = []goldenCase{
	{
		// Agent contract case 1: one selected job with a sibling job.
		name:    "monorepo_ppl_qa_test",
		fixture: monorepo,
		selection: `{"v":1,"targets":[{"block":"Ppl: QA","job":"Test","mode":"selected",` +
			`"tests":["test/ppl/foo_test.exs","test/ppl/bar_test.exs:42"],"env":"TEST_FILE","with_jobs":["Credo"]}]}`,
		schema: relaxedSchema,
	},
	{
		// Case 2: the closure pulls in setup blocks of other services.
		name:      "monorepo_ppl_integration_qa",
		fixture:   monorepo,
		selection: `{"v":1,"targets":[{"block":"Ppl: Integration QA","job":"Integration Test","mode":"whole_job"}]}`,
		schema:    relaxedSchema,
	},
	{
		// Case 3: an include rule with a block glob, and no targets.
		name:      "monorepo_include_qa_credo",
		fixture:   monorepo,
		selection: `{"v":1,"label":"lint","targets":[],"include":[{"block":"*: QA","job":"Credo"}]}`,
		schema:    relaxedSchema,
	},
	{
		// A target plus a profile: the target always runs, while included
		// blocks keep their compiled conditions and force no setup blocks.
		name:    "monorepo_integration_qa_with_credo",
		fixture: monorepo,
		selection: `{"v":1,"targets":[{"block":"Ppl: Integration QA","job":"Integration Test","mode":"whole_job"}],` +
			`"include":[{"block":"*: QA","job":"Credo"}]}`,
		schema: relaxedSchema,
	},
	{
		// Case 4: the selected block compiled to run.when "false", so it and
		// its ancestors are forced to run.
		name:    "monorepo_front_qa_forced",
		fixture: monorepo,
		selection: `{"v":1,"targets":[{"block":"Front: QA","job":"Elixir Tests","mode":"selected",` +
			`"tests":["test/front_web/controllers/a_test.exs","test/front/b_test.exs"],"env":"TEST_FILE",` +
			`"format":"newline","parallelism":1}]}`,
		schema: relaxedSchema,
	},
	{
		// Case 5: no dependencies, so every earlier block is an ancestor.
		name:    "sequential_unit_tests",
		fixture: sequential,
		selection: `{"v":1,"targets":[{"block":"Unit tests","job":"RSpec","mode":"selected",` +
			`"tests":["spec/models/user_spec.rb","spec/models/post_spec.rb:12"],"env":"TEST_FILES"}]}`,
		schema: relaxedSchema,
	},
	{
		// skip.when "true" forces the ancestors; regex format.
		name:    "dag_api_unit_regex",
		fixture: dag,
		selection: `{"v":1,"targets":[{"block":"API: QA","job":"Unit","mode":"selected",` +
			`"tests":["TestUser","TestPost/Create.json"],"env":"TEST_PATTERN","format":"regex","with_jobs":["Lint"]}]}`,
		schema: strictSchema,
	},
	{
		// A runtime condition can't be resolved: a warning, and the ancestors
		// keep their conditions. The include rule uses `?` and `*`.
		name:    "dag_unresolved_condition",
		fixture: dag,
		selection: `{"v":1,"targets":[{"block":"Web: QA","job":"Unit","mode":"whole_job"}],` +
			`"include":[{"block":"API: ?A","job":"L*"}]}`,
		schema: strictSchema,
	},
	{
		// An include rule matching a forced ancestor of a target: forcing wins,
		// so the target's setup still runs.
		name:    "dag_include_forced_ancestor",
		fixture: dag,
		selection: `{"v":1,"targets":[{"block":"API: QA","job":"Unit","mode":"whole_job"}],` +
			`"include":[{"block":"API: Build image"},{"block":"Web: *","job":"Lint"}]}`,
		schema: strictSchema,
	},
	{
		// filters on a selected block; comma format; parallelism set; label;
		// an unknown field is ignored with a warning.
		name:    "dag_web_e2e_comma",
		fixture: dag,
		selection: `{"v":1,"label":"agent run","pipeline_file":".semaphore/semaphore.yml",` +
			`"targets":[{"block":"Web: E2E",` +
			`"job":"E2E","mode":"selected","tests":["tests/login.spec.ts","tests/signup.spec.ts"],"env":"SPECS",` +
			`"format":"comma","parallelism":1,"priority":"high"}]}`,
		schema: strictSchema,
	},
}

func TestGolden(t *testing.T) {
	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			input := normalizedFixture(t, tc.fixture)
			output, summary := applyToYAML(t, input, tc.selection)

			assert.NoError(t, validateYAML(t, tc.schema(t), output), "output must match schemas/v1.0.yml")

			again, _ := applyToYAML(t, input, tc.selection)
			assert.Equal(t, string(output), string(again), "the same input must give the same output")

			got := "# selection\n" + tc.selection + "\n\n# stdout\n" + summary +
				"\n# diff\n" + unifiedDiff(input, output)
			assertGolden(t, filepath.Join(fixturesDir, "golden", tc.name+goldenFileExt), got)
		})
	}
}

// normalizedFixture loads a fixture and writes it back with ToYAML, so that
// diffs only show what the transform changed.
func normalizedFixture(t *testing.T, name string) []byte {
	t.Helper()

	ppl, err := pipelines.LoadFromFile(filepath.Join(fixturesDir, name))
	require.NoError(t, err)

	data, err := ppl.ToYAML()
	require.NoError(t, err)

	return data
}

func applyToYAML(t *testing.T, input []byte, selection string) ([]byte, string) {
	t.Helper()

	sel, err := ParseSelection([]byte(selection))
	require.NoError(t, err)

	ppl, err := pipelines.LoadFromYAML(input)
	require.NoError(t, err)

	result, err := Apply(ppl, sel)
	require.NoError(t, err)

	output, err := ppl.ToYAML()
	require.NoError(t, err)

	return output, result.Summary()
}

func assertGolden(t *testing.T, path string, got string) {
	t.Helper()

	if *update {
		require.NoError(t, os.WriteFile(path, []byte(got), outputFilePerm))

		return
	}

	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run: go test ./pkg/selective -run Golden -update")
	assert.Equal(t, string(want), got)
}
