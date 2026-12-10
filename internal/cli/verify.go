package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/spf13/cobra"
)

func newVerifyCmd(loader *ocichart.Loader, isTTY func(io.Reader) bool) *cobra.Command {
	var opts chartFlags
	var referencePath string
	cmd := &cobra.Command{
		Use:   "verify [flags] <values.yaml>",
		Short: "Check whether Helm values (optionally layered over --base-values) reproduce reference manifests from --reference or stdin. Diagnostics are written to stderr; stdout stays empty.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			valuesPath := args[0]
			values, err := os.ReadFile(valuesPath)
			if err != nil {
				return fmt.Errorf("read values %q: %w", valuesPath, err)
			}
			reference, err := readManifestStream(
				referencePath,
				referencePath != "",
				cmd.InOrStdin(),
				isTTY,
				"reference",
				"reference input required: pass --reference <file> or pipe manifests via stdin",
			)
			if err != nil {
				return err
			}
			baseValues, err := readBaseValues(opts.baseValues)
			if err != nil {
				return err
			}
			if err := helmorph.VerifyValues(cmd.Context(), loader, helmorph.VerifyOptions{
				Source:      opts.chartSource,
				Values:      values,
				Reference:   reference,
				ReleaseName: opts.releaseName,
				Namespace:   opts.namespace,
				BaseValues:  baseValues,
				Diagnostics: cmd.ErrOrStderr(),
			}); err != nil {
				return fmt.Errorf("verify: %w", err)
			}
			return nil
		},
	}
	addChartFlags(cmd, &opts)
	cmd.Flags().StringVar(&referencePath, "reference", "", "Path to reference manifests (file or '-' for stdin; defaults to stdin when omitted).")
	return cmd
}
