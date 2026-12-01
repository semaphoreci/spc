package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/semaphoreci/spc/pkg/selective"
	"github.com/spf13/cobra"
)

const (
	defaultSelectionEnv = "SEM_SELECTION"
	selectionFlag       = "selection"
	selectionEnvFlag    = "selection-env"
)

var selectiveCmd = &cobra.Command{
	Use:   "selective",
	Short: "Selective test runs",
}

var selectiveApplyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Narrow a compiled pipeline to a SEM_SELECTION selection",
	Long: `Rewrites a compiled pipeline so that only the selected jobs, and the blocks
they depend on, run. The selection (SEM_SELECTION v1 JSON) is read from
--selection, or from the env var named by --selection-env (default SEM_SELECTION).

On any error, nothing is written and the exit code is 1.`,
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,

	RunE: func(cmd *cobra.Command, _ []string) error {
		input := fetchRequiredStringFlag(cmd, "input")
		output := fetchRequiredStringFlag(cmd, "output")

		selection, err := readSelection(cmd)
		if err != nil {
			return fmt.Errorf("spc selective apply: %w", err)
		}

		result, err := selective.ApplyFile(selective.Options{
			InputPath:    input,
			OutputPath:   output,
			Selection:    selection,
			PipelineFile: fetchOptionalStringFlag(cmd, "pipeline-file"),
		})
		if err != nil {
			return fmt.Errorf("spc selective apply: %w", err)
		}

		fmt.Print(result.Summary())

		return nil
	},
}

func readSelection(cmd *cobra.Command) ([]byte, error) {
	flags := cmd.Flags()

	if flags.Changed(selectionFlag) && flags.Changed(selectionEnvFlag) {
		return nil, errors.New("use either --selection or --selection-env, not both")
	}

	if flags.Changed(selectionFlag) {
		return []byte(fetchOptionalStringFlag(cmd, selectionFlag)), nil
	}

	name := fetchOptionalStringFlag(cmd, selectionEnvFlag)

	value, ok := os.LookupEnv(name)
	if !ok || value == "" {
		return nil, fmt.Errorf(
			"no selection: the %s env var is empty or not set; pass --selection or --selection-env", name)
	}

	return []byte(value), nil
}

func init() {
	selectiveApplyCmd.Flags().String("input", "", "compiled pipeline YAML file")
	selectiveApplyCmd.Flags().String("output", "", "where to write the rewritten pipeline (may be the input file)")
	selectiveApplyCmd.Flags().String(selectionFlag, "", "SEM_SELECTION v1 JSON")
	selectiveApplyCmd.Flags().String(selectionEnvFlag, defaultSelectionEnv, "env var to read the selection from")
	selectiveApplyCmd.Flags().String("pipeline-file", "",
		"source pipeline file; if its base name isn't the selection's pipeline_file, the input is copied unchanged")

	selectiveCmd.AddCommand(selectiveApplyCmd)
	rootCmd.AddCommand(selectiveCmd)
}
