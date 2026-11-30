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
	chartPath := flags.String("chart", "", "path to a local nxs-universal-chart 3.2.0 archive with bundled dependencies (required)")
	releaseName := flags.String("release-name", "", "Helm release name used for rendering and verification (required)")
	namespace := flags.String("namespace", "", "Kubernetes namespace used for rendering and verification (required)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage:")
		fmt.Fprintln(flags.Output(), "  helmorph convert --chart ./nxs-universal-chart-3.2.0.tgz --release-name prototype --namespace default ./deployment.yaml")
		fmt.Fprintln(flags.Output(), "\nConvert one apps/v1 Deployment with explicit spec.replicas and one explicitly tagged container image.")
		fmt.Fprintln(flags.Output(), "Verified native YAML values are written to stdout. No Kubernetes access, dependency download, or external helm/cue binary is used.")
		fmt.Fprintln(flags.Output(), "\nOptions:")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *chartPath == "" || *releaseName == "" || *namespace == "" || flags.NArg() != 1 {
		fmt.Fprintln(stderr, "--chart, --release-name, and --namespace are required, with exactly one input YAML file")
		flags.Usage()
		return 2
	}

	manifest, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "read input %q: %v\n", flags.Arg(0), err)
		return 1
	}
	values, err := convert.Convert(*chartPath, manifest, *releaseName, *namespace)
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

func printRootUsage(output io.Writer) {
	fmt.Fprintln(output, "Usage: helmorph <command> [options]")
	fmt.Fprintln(output, "\nCommands:")
	fmt.Fprintln(output, "  convert  Convert one Kubernetes Deployment to verified native NXS values")
	fmt.Fprintln(output, "\nRun 'helmorph convert --help' for command options.")
}
