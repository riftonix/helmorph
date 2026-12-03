package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/riftonix/helmorph/internal/convert"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printRootUsage(stderr)
		return 2
	}
	switch args[0] {
	case "convert":
		return runConvert(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stderr)
	case "help", "-h", "--help":
		printRootUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printRootUsage(stderr)
		return 2
	}
}

func runConvert(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("helmorph convert", flag.ContinueOnError)
	flags.SetOutput(stderr)
	chartSource := flags.String("chart-source", "", "OCI chart source, optionally tagged :3.2.5 (default: official NXS registry)")
	releaseName := flags.String("release-name", "", "Helm release name used for rendering and verification (required)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage:")
		fmt.Fprintln(flags.Output(), "  helmorph convert [--chart-source oci://registry.example.com/charts/nxs-universal-chart] --release-name prototype ./deployment.yaml")
		fmt.Fprintln(flags.Output(), "\nConvert one apps/v1 Deployment with explicit spec.replicas and one explicitly tagged container image.")
		fmt.Fprintln(flags.Output(), "Rendering uses the Deployment's metadata.namespace, or default if unset.")
		fmt.Fprintln(flags.Output(), "Verified native YAML values are written to stdout. The pinned chart is fetched anonymously on first use and cached. No Kubernetes access or external helm/cue binary is used.")
		fmt.Fprintln(flags.Output(), "\nOptions:")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *releaseName == "" || flags.NArg() != 1 {
		fmt.Fprintln(stderr, "--release-name is required, with exactly one input YAML file")
		flags.Usage()
		return 2
	}
	if err := validateChartSourceFlag(flags, *chartSource); err != nil {
		fmt.Fprintf(stderr, "chart source: %v\n", err)
		return 2
	}

	manifest, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "read input %q: %v\n", flags.Arg(0), err)
		return 1
	}
	values, err := convert.Convert(*chartSource, manifest, *releaseName)
	if err != nil {
		fmt.Fprintf(stderr, "convert: %v\n", err)
		return 1
	}
	if _, err := stdout.Write(values); err != nil {
		fmt.Fprintf(stderr, "write values: %v\n", err)
		return 1
	}
	return 0
}

func validateChartSourceFlag(flags *flag.FlagSet, raw string) error {
	if raw == "" {
		explicitlySet := false
		flags.Visit(func(current *flag.Flag) {
			if current.Name == "chart-source" {
				explicitlySet = true
			}
		})
		if explicitlySet {
			return errors.New("chart source must not be empty")
		}
	}
	_, err := convert.ParseChartSource(raw)
	return err
}

func printRootUsage(output io.Writer) {
	fmt.Fprintln(output, "Usage: helmorph <command> [options]")
	fmt.Fprintln(output, "\nCommands:")
	fmt.Fprintln(output, "  convert  Convert one Kubernetes Deployment to verified native NXS values")
	fmt.Fprintln(output, "  verify   Check whether Helm values reproduce a reference Deployment")
	fmt.Fprintln(output, "\nRun 'helmorph <command> --help' for command options.")
}

func runVerify(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("helmorph verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	chartSource := flags.String("chart-source", "", "OCI chart source, optionally tagged :3.2.5 (default: official NXS registry)")
	releaseName := flags.String("release-name", "", "Helm release name used for rendering (required)")
	valuesPath := flags.String("values", "", "path to one YAML file containing Helm values (required)")
	referencePath := flags.String("reference", "", "path to one YAML file containing the reference apps/v1 Deployment (required)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage:")
		fmt.Fprintln(flags.Output(), "  helmorph verify [--chart-source oci://registry.example.com/charts/nxs-universal-chart] --release-name prototype --values values.yaml --reference deployment.yaml")
		fmt.Fprintln(flags.Output(), "\nRendering uses the reference Deployment's metadata.namespace, or default if unset.")
		fmt.Fprintln(flags.Output(), "\nExit codes: 0 if the rendered resources match, 1 on verification error, 2 on invalid arguments.")
		fmt.Fprintln(flags.Output(), "Diagnostics are written to stderr. No values are written to stdout or to a file.")
		fmt.Fprintln(flags.Output(), "\nOptions:")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *releaseName == "" || *valuesPath == "" || *referencePath == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "--release-name, --values, and --reference are required; positional arguments are not accepted")
		flags.Usage()
		return 2
	}
	if err := validateChartSourceFlag(flags, *chartSource); err != nil {
		fmt.Fprintf(stderr, "chart source: %v\n", err)
		return 2
	}

	values, err := os.ReadFile(*valuesPath)
	if err != nil {
		fmt.Fprintf(stderr, "read values %q: %v\n", *valuesPath, err)
		return 1
	}
	reference, err := os.ReadFile(*referencePath)
	if err != nil {
		fmt.Fprintf(stderr, "read reference %q: %v\n", *referencePath, err)
		return 1
	}
	if err := convert.VerifyValues(*chartSource, values, reference, *releaseName); err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}
	return 0
}
