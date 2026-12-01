package selective

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/semaphoreci/spc/pkg/pipelines"
)

const outputFilePerm = 0644

// Options configure ApplyFile.
type Options struct {
	// InputPath is the compiled pipeline YAML. OutputPath may be the same file.
	InputPath  string
	OutputPath string

	// Selection is the raw SEM_SELECTION JSON.
	Selection []byte

	// PipelineFile is the path of the source pipeline file the input was
	// compiled from. When set and its base name differs from the selection's
	// pipeline_file, the input is copied to the output unchanged. When empty,
	// the check is skipped.
	PipelineFile string
}

// ApplyFile applies a selection to a compiled pipeline file. On any error the
// output file is left untouched; the result is written with a rename, so a
// reader never sees a partial file.
func ApplyFile(opts Options) (*Result, error) {
	sel, err := ParseSelection(opts.Selection)
	if err != nil {
		return nil, err
	}

	// #nosec
	input, err := os.ReadFile(opts.InputPath)
	if err != nil {
		return nil, err
	}

	if opts.PipelineFile != "" && !sel.AppliesTo(opts.PipelineFile) {
		return passThrough(opts, sel, input)
	}

	ppl, err := pipelines.LoadFromYAML(input)
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", opts.InputPath, err)
	}

	result, err := Apply(ppl, sel)
	if err != nil {
		return nil, err
	}

	output, err := ppl.ToYAML()
	if err != nil {
		return nil, err
	}

	return result, writeAtomically(opts.OutputPath, output)
}

func passThrough(opts Options, sel *Selection, input []byte) (*Result, error) {
	result := &Result{
		NotAppliedReason: fmt.Sprintf(
			"the selection is for %q, not %q; the pipeline is left unchanged.",
			filepath.Base(sel.PipelineFile), filepath.Base(opts.PipelineFile)),
	}

	return result, writeAtomically(opts.OutputPath, input)
}

func writeAtomically(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}

	tmpPath := tmp.Name()

	err = writeAndClose(tmp, data)
	if err == nil {
		err = os.Chmod(tmpPath, outputFilePerm)
	}

	if err == nil {
		err = os.Rename(tmpPath, path)
	}

	if err != nil {
		_ = os.Remove(tmpPath)
	}

	return err
}

func writeAndClose(file *os.File, data []byte) error {
	_, err := file.Write(data)
	closeErr := file.Close()

	if err != nil {
		return err
	}

	return closeErr
}
