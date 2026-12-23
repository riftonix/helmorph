package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/spf13/cobra"
)

type chartFlags struct {
	chartSource ocichart.Source
	releaseName string
	namespace   string
	baseValues  []string
}

type chartSourceValue struct {
	target *ocichart.Source
	set    bool
}

func (v *chartSourceValue) String() string {
	if !v.set || v.target == nil {
		return ""
	}
	return v.target.String()
}

func (v *chartSourceValue) Set(raw string) error {
	if err := v.target.UnmarshalText([]byte(raw)); err != nil {
		return err
	}
	v.set = true
	return nil
}

func (v *chartSourceValue) Type() string {
	return "SOURCE"
}

// Run executes the helmorph CLI with the provided streams and returns the process exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runWithTTYCheck(ctx, args, stdin, stdout, stderr, isInteractiveTerminal)
}

func runWithTTYCheck(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, isTTY func(io.Reader) bool) int {
	cmd := newRootCmd(ocichart.DefaultLoader(), isTTY)
	if stdin != nil {
		cmd.SetIn(stdin)
	}
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(stderr, "helmorph: %v\n", err)
		return 1
	}
	return 0
}

func isInteractiveTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func newRootCmd(loader *ocichart.Loader, isTTY func(io.Reader) bool) *cobra.Command {
	if isTTY == nil {
		isTTY = isInteractiveTerminal
	}
	cmd := &cobra.Command{
		Use:           "helmorph",
		Short:         "Convert Kubernetes manifests to verified NXS Helm values without Kubernetes access or external helm/cue binaries.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.AddCommand(newConvertCmd(loader, isTTY), newVerifyCmd(loader, isTTY), newBasifyCmd())
	return cmd
}

func addChartFlags(cmd *cobra.Command, opts *chartFlags) {
	cmd.Flags().Var(&chartSourceValue{target: &opts.chartSource}, "chart-source", fmt.Sprintf("OCI chart source, optionally tagged :%s (default: official NXS registry).", ocichart.SupportedChartVersion))
	cmd.Flags().StringVar(&opts.releaseName, "release-name", "", "Helm release name used for rendering and verification (optional; inferred from input when unambiguous).")
	cmd.Flags().StringVar(&opts.namespace, "namespace", "", "Helm release namespace used only for internal rendering (optional; never emitted into native values).")
	cmd.Flags().StringArrayVar(&opts.baseValues, "base-values", nil, "Path to a base Helm values YAML file (repeatable; merged left-to-right before overlay).")
}

func readBaseValues(paths []string) ([][]byte, error) {
	layers := make([][]byte, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read base values %q: %w", path, err)
		}
		layers[i] = data
	}
	return layers, nil
}

func readManifestStream(path string, explicit bool, stdin io.Reader, isTTY func(io.Reader) bool, label, missingMsg string) ([]byte, error) {
	if !explicit {
		if stdin == nil || isTTY(stdin) {
			return nil, errors.New(missingMsg)
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read %s from stdin: %w", label, err)
		}
		return data, nil
	}
	if path == "-" {
		if stdin == nil {
			return nil, errors.New(missingMsg)
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read %s from stdin: %w", label, err)
		}
		return data, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s %q: %w", label, path, err)
	}
	return data, nil
}
