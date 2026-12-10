package cli

import (
	"fmt"
	"io"

	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/spf13/cobra"
)

func newConvertCmd(loader *ocichart.Loader, isTTY func(io.Reader) bool) *cobra.Command {
	var opts chartFlags
	var strict bool
	cmd := &cobra.Command{
		Use:   "convert [flags] [manifest.yaml | -]",
		Short: "Convert Kubernetes manifests (file, stdin, or `helm get all`) to verified NXS YAML values on stdout. The pinned chart is fetched anonymously on first use and cached.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var manifestPath string
			if len(args) == 1 {
				manifestPath = args[0]
			}
			manifest, err := readManifestStream(
				manifestPath,
				len(args) == 1,
				cmd.InOrStdin(),
				isTTY,
				"input",
				"manifest input required: pass a file path or pipe manifests via stdin",
			)
			if err != nil {
				return err
			}
			baseValues, err := readBaseValues(opts.baseValues)
			if err != nil {
				return err
			}
			values, err := helmorph.Convert(cmd.Context(), loader, helmorph.ConvertOptions{
				Source:      opts.chartSource,
				Manifest:    manifest,
				ReleaseName: opts.releaseName,
				Namespace:   opts.namespace,
				BaseValues:  baseValues,
				Strict:      strict,
				Diagnostics: cmd.ErrOrStderr(),
			})
			if err != nil {
				return fmt.Errorf("convert: %w", err)
			}
			if _, err := cmd.OutOrStdout().Write(values); err != nil {
				return fmt.Errorf("write values: %w", err)
			}
			return nil
		},
	}
	addChartFlags(cmd, &opts)
	cmd.Flags().BoolVar(&strict, "strict", false, "Disable extraDeploy fallback and fail if any resource cannot be mapped natively.")
	return cmd
}
