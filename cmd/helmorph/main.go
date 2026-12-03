package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/alecthomas/kong"
	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/ocichart"
)

type cliOptions struct {
	Convert convertCmd `cmd:"" help:"Convert one apps/v1 Deployment with explicit spec.replicas and one tagged container image to verified native YAML values on stdout. The pinned chart is fetched anonymously on first use and cached."`
	Verify  verifyCmd  `cmd:"" help:"Check whether Helm values reproduce a reference apps/v1 Deployment. Diagnostics are written to stderr; stdout stays empty."`
}

type chartFlags struct {
	ChartSource ocichart.Source `name:"chart-source" placeholder:"SOURCE" help:"OCI chart source, optionally tagged :3.2.5 (default: official NXS registry)."`
	ReleaseName string          `name:"release-name" required:"" help:"Helm release name used for rendering and verification."`
}

type convertCmd struct {
	chartFlags
	Manifest string `arg:"" name:"manifest.yaml" help:"Path to one YAML file containing an apps/v1 Deployment."`
}

type verifyCmd struct {
	chartFlags
	Values    string `required:"" help:"Path to one YAML file containing Helm values."`
	Reference string `required:"" help:"Path to one YAML file containing the reference apps/v1 Deployment."`
}

type runEnv struct {
	ctx    context.Context
	stdout io.Writer
	loader *ocichart.Loader
}

type exitSentinel int

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) (exit int) {
	defer func() {
		if r := recover(); r != nil {
			if code, ok := r.(exitSentinel); ok {
				exit = int(code)
				return
			}
			panic(r)
		}
	}()

	var cli cliOptions
	parser, err := kong.New(
		&cli,
		kong.Name("helmorph"),
		kong.Description("Convert Kubernetes manifests to verified NXS Helm values without Kubernetes access or external helm/cue binaries."),
		kong.Writers(stdout, stderr),
		kong.Exit(func(code int) { panic(exitSentinel(code)) }),
	)
	if err != nil {
		fmt.Fprintf(stderr, "helmorph: %v\n", err)
		return 1
	}

	kctx, err := parser.Parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "helmorph: %v\n", err)
		return 1
	}
	if err := kctx.Run(&runEnv{ctx: ctx, stdout: stdout, loader: ocichart.DefaultLoader()}); err != nil {
		fmt.Fprintf(stderr, "helmorph: %v\n", err)
		return 1
	}
	return 0
}

func (c *convertCmd) Run(env *runEnv) error {
	manifest, err := os.ReadFile(c.Manifest)
	if err != nil {
		return fmt.Errorf("read input %q: %w", c.Manifest, err)
	}
	values, err := helmorph.Convert(env.ctx, env.loader, c.ChartSource, manifest, c.ReleaseName)
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	if _, err := env.stdout.Write(values); err != nil {
		return fmt.Errorf("write values: %w", err)
	}
	return nil
}

func (c *verifyCmd) Run(env *runEnv) error {
	values, err := os.ReadFile(c.Values)
	if err != nil {
		return fmt.Errorf("read values %q: %w", c.Values, err)
	}
	reference, err := os.ReadFile(c.Reference)
	if err != nil {
		return fmt.Errorf("read reference %q: %w", c.Reference, err)
	}
	if err := helmorph.VerifyValues(env.ctx, env.loader, c.ChartSource, values, reference, c.ReleaseName); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	return nil
}
