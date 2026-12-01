package selective

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	validSelection   = `{"v":1,"targets":[{"block":"Unit tests","job":"RSpec","mode":"whole_job"}]}`
	invalidSelection = `{"v":1,"targets":[{"block":"Unit tests","job":"RSpec","mode":"selected",` +
		`"tests":["a;b"],"env":"T"}]}`
	previousOutput = "previous output\n"
)

func copyFixture(t *testing.T, dir string, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(fixturesDir, name))
	require.NoError(t, err)

	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, data, outputFilePerm))

	return path
}

func TestApplyFileWritesOutput(t *testing.T) {
	dir := t.TempDir()
	input := copyFixture(t, dir, sequential)
	output := filepath.Join(dir, "out.yml")

	result, err := ApplyFile(Options{InputPath: input, OutputPath: output, Selection: []byte(validSelection)})
	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.Equal(t, "Sequential [selective]", result.PipelineName)

	data, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.NoError(t, validateYAML(t, relaxedSchema(t), data))

	info, err := os.Stat(output)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(outputFilePerm), info.Mode().Perm())
	assertOnlyFiles(t, dir, sequential, "out.yml")
}

func TestApplyFileInPlace(t *testing.T) {
	dir := t.TempDir()
	path := copyFixture(t, dir, sequential)

	_, err := ApplyFile(Options{InputPath: path, OutputPath: path, Selection: []byte(validSelection)})
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "name: Sequential [selective]")
	assertOnlyFiles(t, dir, sequential)
}

// Agent contract case 6: on failure the output is left untouched.
func TestApplyFileLeavesOutputUntouchedOnError(t *testing.T) {
	selections := map[string]string{
		"invalid selection":   invalidSelection,
		"unsupported version": `{"v":2}`,
		"not JSON":            `{`,
	}

	for name, selection := range selections {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			input := copyFixture(t, dir, sequential)
			existing := filepath.Join(dir, "existing.yml")
			missing := filepath.Join(dir, "missing.yml")
			require.NoError(t, os.WriteFile(existing, []byte(previousOutput), outputFilePerm))

			_, err := ApplyFile(Options{InputPath: input, OutputPath: existing, Selection: []byte(selection)})
			require.Error(t, err)

			_, err = ApplyFile(Options{InputPath: input, OutputPath: missing, Selection: []byte(selection)})
			require.Error(t, err)

			data, err := os.ReadFile(existing)
			require.NoError(t, err)
			assert.Equal(t, previousOutput, string(data))
			assertOnlyFiles(t, dir, sequential, "existing.yml")
		})
	}
}

func TestApplyFileInPlaceLeavesInputUntouchedOnError(t *testing.T) {
	dir := t.TempDir()
	path := copyFixture(t, dir, sequential)
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	_, err = ApplyFile(Options{InputPath: path, OutputPath: path, Selection: []byte(invalidSelection)})
	require.Error(t, err)

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestApplyFileChecksPipelineFile(t *testing.T) {
	dir := t.TempDir()
	input := copyFixture(t, dir, sequential)
	original, err := os.ReadFile(input)
	require.NoError(t, err)

	output := filepath.Join(dir, "other.yml")
	result, err := ApplyFile(Options{
		InputPath: input, OutputPath: output, Selection: []byte(validSelection), PipelineFile: ".semaphore/deploy.yml",
	})
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.Equal(t,
		"Selective run: the selection is for \"semaphore.yml\", not \"deploy.yml\"; the pipeline is left unchanged.\n",
		result.Summary())

	copied, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, string(original), string(copied))

	result, err = ApplyFile(Options{
		InputPath:    input,
		OutputPath:   output,
		Selection:    []byte(validSelection),
		PipelineFile: "/repo/.semaphore/semaphore.yml",
	})
	require.NoError(t, err)
	assert.True(t, result.Applied)
}

func TestApplyFileMissingInput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "out.yml")

	_, err := ApplyFile(Options{
		InputPath: filepath.Join(dir, "nope.yml"), OutputPath: output, Selection: []byte(validSelection),
	})
	require.Error(t, err)
	assertOnlyFiles(t, dir)
}

// assertOnlyFiles checks that no temporary files were left behind.
func assertOnlyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	found := []string{}
	for _, entry := range entries {
		found = append(found, entry.Name())
	}

	assert.ElementsMatch(t, names, found)
}
