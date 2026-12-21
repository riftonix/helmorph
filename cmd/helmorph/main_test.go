package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/ocichart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestConvertCommandEndToEnd(t *testing.T) {
	t.Parallel()

	binary := filepath.Join(t.TempDir(), "helmorph")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	baselinePath := testDataPath(t, "baseline-deployment.yaml")
	command := exec.Command(binary, "convert", "--release-name", "prototype", baselinePath)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("baseline conversion failed: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deployments:") || !strings.Contains(stdout.String(), "imageTag:") || strings.Contains(stdout.String(), "extraDeploy:") {
		t.Fatalf("unexpected values output:\n%s", stdout.String())
	}
	assertVerifiedValues(t, baselinePath, stdout.Bytes())

	variant := readBaseline(t)
	selector, found, err := unstructured.NestedMap(variant.Object, "spec", "selector", "matchLabels")
	if err != nil || !found {
		t.Fatalf("read selector: found %v, err %v", found, err)
	}
	selector["app.kubernetes.io/name"] = "different"
	if err := unstructured.SetNestedMap(variant.Object, selector, "spec", "selector", "matchLabels"); err != nil {
		t.Fatal(err)
	}
	variantYAML, err := yaml.Marshal(variant.Object)
	if err != nil {
		t.Fatal(err)
	}
	variantPath := filepath.Join(t.TempDir(), "changed-selector.yaml")
	if err := os.WriteFile(variantPath, variantYAML, 0o600); err != nil {
		t.Fatal(err)
	}

	command = exec.Command(binary, "convert", "--strict", "--release-name", "prototype", variantPath)
	stdout.Reset()
	stderr.Reset()
	command.Stdout = &stdout
	command.Stderr = &stderr
	err = command.Run()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() == 0 {
		t.Fatalf("expected nonzero exit for changed selector in strict mode, got %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout for failed conversion, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector diagnostic, got %s", stderr.String())
	}

	// End-to-end pipe of `helm get all` (with HOOKS + MANIFEST + CRD) into convert and verify without --release-name.
	helmGetAll := `NAME: prototype
NAMESPACE: prod
STATUS: deployed
HOOKS:
---
apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migrate
  annotations:
    helm.sh/hook: pre-upgrade
    helm.sh/hook-weight: "0"
    helm.sh/hook-delete-policy: before-hook-creation
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: busybox:1.36
MANIFEST:
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
spec:
  replicas: 2
  selector:
    matchLabels:
      app: web
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
        - name: web
          image: nginx:1.27.5
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: prototype-route
  namespace: prod
  annotations:
    expr: "{{ $labels.app }}"
spec:
  hostnames:
    - prototype.example.com
---
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: prototype-metrics
  namespace: prod
  annotations:
    expr: "{{ $labels.app }}"
spec:
  endpoints:
    - port: metrics
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: prototype-monitor
  namespace: prod
  annotations:
    expr: "{{ $labels.app }}"
spec:
  endpoints:
    - port: metrics
NOTES:
Installed!
`
	command = exec.Command(binary, "convert")
	command.Stdin = strings.NewReader(helmGetAll)
	stdout.Reset()
	stderr.Reset()
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("piped helm get all convert failed: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "inferred --release-name=prototype") || !strings.Contains(stderr.String(), "fallback to extraDeploy.") {
		t.Fatalf("expected inferred release name and fallback diagnostics on stderr, got %q", stderr.String())
	}
	pipedValues := filepath.Join(t.TempDir(), "piped-values.yaml")
	if err := os.WriteFile(pipedValues, stdout.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	verifyCmd := exec.Command(binary, "verify", pipedValues)
	verifyCmd.Stdin = strings.NewReader(helmGetAll)
	var vOut, vErr bytes.Buffer
	verifyCmd.Stdout = &vOut
	verifyCmd.Stderr = &vErr
	if err := verifyCmd.Run(); err != nil || vOut.Len() != 0 {
		t.Fatalf("piped helm get all verify failed: err=%v stdout=%q stderr=%q", err, vOut.String(), vErr.String())
	}
}

func assertVerifiedValues(t *testing.T, inputPath string, values []byte) {
	t.Helper()
	loaded, err := ocichart.DefaultLoader().Load(context.Background(), ocichart.Source{})
	if err != nil {
		t.Fatal(err)
	}
	inputBytes, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := manifest.Decode(inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	renderedYAML, err := helmorph.Render(loaded, values, "prototype", "default")
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		t.Fatal(err)
	}
	if err := manifest.VerifySet(inputs, rendered, "default").Err(); err != nil {
		t.Fatalf("CLI emitted unverified values: %v", err)
	}
}

func readBaseline(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	data, err := os.ReadFile(testDataPath(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	resources, err := manifest.Decode(data)
	if err != nil || len(resources) != 1 {
		t.Fatalf("decode baseline: len=%d err=%v", len(resources), err)
	}
	return resources[0]
}

func testDataPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}
