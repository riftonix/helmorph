package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/spf13/cobra"
)

type chartFlags struct {
	chartSource ocichart.Source
	releaseName string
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

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd := newRootCmd(ocichart.DefaultLoader())
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(stderr, "helmorph: %v\n", err)
		return 1
	}
	return 0
}

func newRootCmd(loader *ocichart.Loader) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "helmorph",
		Short:         "Convert Kubernetes manifests to verified NXS Helm values without Kubernetes access or external helm/cue binaries.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.AddCommand(newConvertCmd(loader), newVerifyCmd(loader))
	return cmd
}

func addChartFlags(cmd *cobra.Command, opts *chartFlags) {
	cmd.Flags().Var(&chartSourceValue{target: &opts.chartSource}, "chart-source", "OCI chart source, optionally tagged :3.2.5 (default: official NXS registry).")
	cmd.Flags().StringVar(&opts.releaseName, "release-name", "", "Helm release name used for rendering and verification.")
	_ = cmd.MarkFlagRequired("release-name")
}

func newConvertCmd(loader *ocichart.Loader) *cobra.Command {
	var opts chartFlags
	cmd := &cobra.Command{
		Use:   "convert [flags] <manifest.yaml>",
		Short: "Convert one apps/v1 Deployment with explicit spec.replicas and one tagged container image to verified native YAML values on stdout. The pinned chart is fetched anonymously on first use and cached.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifestPath := args[0]
			manifest, err := os.ReadFile(manifestPath)
			if err != nil {
				return fmt.Errorf("read input %q: %w", manifestPath, err)
			}
			values, err := helmorph.Convert(cmd.Context(), loader, opts.chartSource, manifest, opts.releaseName)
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
	return cmd
}

func newVerifyCmd(loader *ocichart.Loader) *cobra.Command {
	var opts chartFlags
	var valuesPath, referencePath string
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Check whether Helm values reproduce a reference apps/v1 Deployment. Diagnostics are written to stderr; stdout stays empty.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			values, err := os.ReadFile(valuesPath)
			if err != nil {
				return fmt.Errorf("read values %q: %w", valuesPath, err)
			}
			reference, err := os.ReadFile(referencePath)
			if err != nil {
				return fmt.Errorf("read reference %q: %w", referencePath, err)
			}
			if err := helmorph.VerifyValues(cmd.Context(), loader, opts.chartSource, values, reference, opts.releaseName); err != nil {
				return fmt.Errorf("verify: %w", err)
			}
			return nil
		},
	}
	addChartFlags(cmd, &opts)
	cmd.Flags().StringVar(&valuesPath, "values", "", "Path to one YAML file containing Helm values.")
	cmd.Flags().StringVar(&referencePath, "reference", "", "Path to one YAML file containing the reference apps/v1 Deployment.")
	_ = cmd.MarkFlagRequired("values")
	_ = cmd.MarkFlagRequired("reference")
	return cmd
}
