package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	convertpkg "github.com/riftonix/helmorph/internal/convert"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestConvertHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr.String())
	}
	help := stderr.String()
	for _, expected := range []string{"--chart", "--release-name", "deployment.yaml", "stdout"} {
		if !strings.Contains(help, expected) {
			t.Errorf("help does not document %q:\n%s", expected, help)
		}
	}
	if strings.Contains(help, "--namespace") {
		t.Errorf("help still documents --namespace:\n%s", help)
	}
}

func TestVerifyArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"verify", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "--namespace") {
		t.Errorf("help still documents --namespace:\n%s", stderr.String())
	}
	base := []string{"verify", "--chart", "chart.tgz", "--release-name", "prototype", "--values", "values.yaml", "--reference", "deployment.yaml"}
	for index := 1; index < len(base); index += 2 {
		name := base[index]
		if !strings.Contains(stderr.String(), name) {
			t.Errorf("help does not document %s", name)
		}
		t.Run("missing "+name, func(t *testing.T) {
			args := append(append([]string{}, base[:index]...), base[index+2:]...)
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), name) {
				t.Fatalf("expected usage error for missing %s: exit %d, stdout %q, stderr %q", name, code, stdout.String(), stderr.String())
			}
		})
	}

	stdout.Reset()
	stderr.Reset()
	args := append(base, "extra.yaml")
	if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "positional arguments are not accepted") {
		t.Fatalf("expected positional argument rejection: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestCommandsRejectNamespaceFlag(t *testing.T) {
	for _, command := range []string{"convert", "verify"} {
		t.Run(command, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{command, "--namespace", "default"}, &stdout, &stderr)
			if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "flag provided but not defined: -namespace") {
				t.Fatalf("expected an unknown flag error: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestDeploymentNamespace(t *testing.T) {
	chartPath := testChartArchive(t)
	valuesPath := testDataPath(t, "baseline-values.yaml")
	tests := []struct {
		name          string
		namespaceYAML string
	}{
		{name: "non-default namespace", namespaceYAML: "  namespace: staging\n"},
		{name: "missing namespace"},
		{name: "empty namespace", namespaceYAML: "  namespace: \"\"\n"},
		{name: "namespace key without a value", namespaceYAML: "  namespace:\n"},
	}
	baseline, err := os.ReadFile(testDataPath(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	namespaceLine := []byte("  namespace: default\n")
	if !bytes.Contains(baseline, namespaceLine) {
		t.Fatal("baseline Deployment must declare the default namespace")
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := bytes.Replace(baseline, namespaceLine, []byte(test.namespaceYAML), 1)
			manifestPath := filepath.Join(t.TempDir(), "deployment.yaml")
			if err := os.WriteFile(manifestPath, manifest, 0o600); err != nil {
				t.Fatal(err)
			}

			t.Run("convert", func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run([]string{"convert", "--chart", chartPath, "--release-name", "prototype", manifestPath}, &stdout, &stderr)
				if code != 0 || !strings.Contains(stdout.String(), "deployments:") {
					t.Fatalf("expected native values: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
				}
			})
			t.Run("verify", func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run([]string{"verify", "--chart", chartPath, "--release-name", "prototype", "--values", valuesPath, "--reference", manifestPath}, &stdout, &stderr)
				if code != 0 || stdout.Len() != 0 {
					t.Fatalf("expected a match: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
				}
			})
		})
	}
}

func TestVerifyCommand(t *testing.T) {
	chartPath := testChartArchive(t)
	valuesPath := testDataPath(t, "baseline-values.yaml")
	baseline, err := os.ReadFile(valuesPath)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		values     []byte
		exitCode   int
		diagnostic string
	}{
		{name: "baseline"},
		{
			name:       "replica count mismatch",
			values:     bytes.Replace(baseline, []byte("replicas: 3"), []byte("replicas: 4"), 1),
			exitCode:   1,
			diagnostic: "spec.replicas",
		},
		{
			name: "extra resource",
			values: append(bytes.Clone(baseline), []byte(`
extraDeploy:
  extra:
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: extra
      namespace: default
`)...),
			exitCode:   1,
			diagnostic: "unexpected resource v1 default/extra ConfigMap",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selectedValues := valuesPath
			if test.values != nil {
				selectedValues = filepath.Join(t.TempDir(), "values.yaml")
				if err := os.WriteFile(selectedValues, test.values, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := run([]string{
				"verify", "--chart", chartPath, "--release-name", "prototype",
				"--values", selectedValues, "--reference", testDataPath(t, "baseline-deployment.yaml"),
			}, &stdout, &stderr)
			if code != test.exitCode || stdout.Len() != 0 {
				t.Fatalf("expected exit %d and empty stdout: exit %d, stdout %q, stderr %q", test.exitCode, code, stdout.String(), stderr.String())
			}
			if test.diagnostic != "" && !strings.Contains(stderr.String(), test.diagnostic) {
				t.Fatalf("expected stderr to contain %q, got %q", test.diagnostic, stderr.String())
			}
		})
	}
}

func TestUnsupportedChartVersion(t *testing.T) {
	chartPath := writeChartArchive(t, "3.1.0")
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"convert",
		"--chart", chartPath,
		"--release-name", "prototype",
		testDataPath(t, "baseline-deployment.yaml"),
	}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("expected unsupported chart version to fail")
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "unsupported chart version") || !strings.Contains(stderr.String(), "3.1.0") {
		t.Fatalf("unexpected diagnostic: %s", stderr.String())
	}
}

func TestConvertCommandEndToEnd(t *testing.T) {
	chartPath := testChartArchive(t)
	binary := filepath.Join(t.TempDir(), "helmorph")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}

	baselinePath := testDataPath(t, "baseline-deployment.yaml")
	command := exec.Command(binary, "convert", "--chart", chartPath, "--release-name", "prototype", baselinePath)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("baseline conversion failed: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deployments:") || !strings.Contains(stdout.String(), "imageTag:") || strings.Contains(stdout.String(), "extraDeploy:") {
		t.Fatalf("unexpected values output:\n%s", stdout.String())
	}
	assertVerifiedValues(t, chartPath, baselinePath, stdout.Bytes())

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

	command = exec.Command(binary, "convert", "--chart", chartPath, "--release-name", "prototype", variantPath)
	stdout.Reset()
	stderr.Reset()
	command.Stdout = &stdout
	command.Stderr = &stderr
	err = command.Run()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() == 0 {
		t.Fatalf("expected nonzero exit for changed selector, got %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout for failed conversion, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector diagnostic, got %s", stderr.String())
	}
}

func assertVerifiedValues(t *testing.T, chartPath, inputPath string, values []byte) {
	t.Helper()
	loaded, err := convertpkg.LoadChart(chartPath)
	if err != nil {
		t.Fatal(err)
	}
	inputBytes, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	input, err := convertpkg.ReadSingleDeployment(inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	renderedYAML, err := convertpkg.Render(loaded, values, "prototype", "default")
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := convertpkg.DecodeResources(renderedYAML)
	if err != nil {
		t.Fatal(err)
	}
	if err := convertpkg.Verify(input, rendered); err != nil {
		t.Fatalf("CLI emitted unverified values: %v", err)
	}
}

func readBaseline(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	data, err := os.ReadFile(testDataPath(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := convertpkg.ReadSingleDeployment(data)
	if err != nil {
		t.Fatal(err)
	}
	return baseline
}

func testChartArchive(t *testing.T) string {
	t.Helper()
	path := testDataPath(t, "nxs-universal-chart-3.2.0.tgz")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("NXS archive is not present; run the helm pull command from testdata/README.md")
	} else if err != nil {
		t.Fatal(err)
	}
	return path
}

func testDataPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func writeChartArchive(t *testing.T, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chart.tgz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)
	content := []byte(fmt.Sprintf("apiVersion: v2\nname: nxs-universal-chart\nversion: %s\n", version))
	if err := tarWriter.WriteHeader(&tar.Header{Name: "nxs-universal-chart/Chart.yaml", Mode: 0o600, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
