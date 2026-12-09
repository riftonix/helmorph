package main

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/riftonix/helmorph/internal/ocichart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestConvertHelp(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"convert", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr.String())
	}
	help := stdout.String()
	for _, expected := range []string{"--chart-source", "--release-name", "--base-values", "manifest.yaml", "stdout", "cached"} {
		if !strings.Contains(help, expected) {
			t.Errorf("help does not document %q:\n%s", expected, help)
		}
	}
	for _, removed := range []string{"--namespace", "--chart "} {
		if strings.Contains(help, removed) {
			t.Errorf("help still documents removed %q:\n%s", removed, help)
		}
	}
}

func TestVerifyArguments(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"verify", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr.String())
	}
	help := stdout.String()
	if strings.Contains(help, "--namespace") {
		t.Errorf("help still documents --namespace:\n%s", help)
	}
	if !strings.Contains(help, "--chart-source") || !strings.Contains(help, "--base-values") || strings.Contains(help, "--chart ") {
		t.Errorf("verify help does not describe the chart flags correctly:\n%s", help)
	}

	base := []string{"verify", "--release-name", "prototype", "--values", "values.yaml", "--reference", "deployment.yaml"}
	for index := 1; index < len(base); index += 2 {
		name := base[index]
		if !strings.Contains(help, name) {
			t.Errorf("help does not document %s", name)
		}
		t.Run("missing "+name, func(t *testing.T) {
			t.Parallel()
			args := append(append([]string{}, base[:index]...), base[index+2:]...)
			var stdout, stderr bytes.Buffer
			flagName := strings.TrimPrefix(name, "--")
			if code := run(context.Background(), args, &stdout, &stderr); code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), flagName) {
				t.Fatalf("expected nonzero error for missing %s: exit %d, stdout %q, stderr %q", name, code, stdout.String(), stderr.String())
			}
		})
	}

	stdout.Reset()
	stderr.Reset()
	args := append(base, "extra.yaml")
	if code := run(context.Background(), args, &stdout, &stderr); code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "extra.yaml") {
		t.Fatalf("expected positional argument rejection: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestCommandsRejectRemovedFlags(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		for _, flag := range []string{"--namespace", "--chart"} {
			t.Run(command+" "+flag, func(t *testing.T) {
				t.Parallel()
				var stdout, stderr bytes.Buffer
				code := run(context.Background(), []string{command, flag, "value"}, &stdout, &stderr)
				if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "unknown flag: "+flag) {
					t.Fatalf("expected unknown flag rejection for %s: exit %d, stdout %q, stderr %q", flag, code, stdout.String(), stderr.String())
				}
			})
		}
	}
}

func TestDeploymentNamespace(t *testing.T) {
	t.Parallel()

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
			t.Parallel()
			manifest := bytes.Replace(baseline, namespaceLine, []byte(test.namespaceYAML), 1)
			manifestPath := filepath.Join(t.TempDir(), "deployment.yaml")
			if err := os.WriteFile(manifestPath, manifest, 0o600); err != nil {
				t.Fatal(err)
			}

			t.Run("convert", func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run(context.Background(), []string{"convert", "--release-name", "prototype", manifestPath}, &stdout, &stderr)
				if code != 0 || !strings.Contains(stdout.String(), "deployments:") {
					t.Fatalf("expected native values: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
				}
			})
			t.Run("verify", func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run(context.Background(), []string{"verify", "--release-name", "prototype", "--values", valuesPath, "--reference", manifestPath}, &stdout, &stderr)
				if code != 0 || stdout.Len() != 0 {
					t.Fatalf("expected a match: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
				}
			})
		})
	}
}

func TestVerifyCommand(t *testing.T) {
	t.Parallel()

	valuesPath := testDataPath(t, "baseline-values.yaml")
	baseline, err := os.ReadFile(valuesPath)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		values     []byte
		wantFail   bool
		diagnostic string
	}{
		{name: "baseline"},
		{
			name:       "replica count mismatch",
			values:     bytes.Replace(baseline, []byte("replicas: 3"), []byte("replicas: 4"), 1),
			wantFail:   true,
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
			wantFail:   true,
			diagnostic: "unexpected resource v1 default/extra ConfigMap",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			selectedValues := valuesPath
			if test.values != nil {
				selectedValues = filepath.Join(t.TempDir(), "values.yaml")
				if err := os.WriteFile(selectedValues, test.values, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), []string{
				"verify", "--release-name", "prototype",
				"--values", selectedValues, "--reference", testDataPath(t, "baseline-deployment.yaml"),
			}, &stdout, &stderr)
			if (code != 0) != test.wantFail || stdout.Len() != 0 {
				t.Fatalf("unexpected result (wantFail=%v): exit %d, stdout %q, stderr %q", test.wantFail, code, stdout.String(), stderr.String())
			}
			if test.diagnostic != "" && !strings.Contains(stderr.String(), test.diagnostic) {
				t.Fatalf("expected stderr to contain %q, got %q", test.diagnostic, stderr.String())
			}
		})
	}
}

func TestVerifyCommandWithBaseValues(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	base1 := writeFile("base1.yaml", "defaultImage: nginx\ndefaultImageTag: \"1.26.0\"\n")
	base2 := writeFile("base2.yaml", "defaultImageTag: \"1.27.5\"\n")
	baseWithService := writeFile("base-svc.yaml", `defaultImage: nginx
defaultImageTag: "1.27.5"
services:
  api:
    ports:
      - port: 80
        targetPort: 8080
`)
	overlay := writeFile("overlay.yaml", "deployments:\n  web:\n    replicas: 3\n    containers:\n      app: {}\n")
	overlayDisableSvc := writeFile("overlay-disable.yaml", `services:
  api:
    disabled: true
deployments:
  web:
    replicas: 3
    containers:
      app: {}
`)
	malformed := writeFile("malformed.yaml", "a: [unclosed\n")
	referencePath := testDataPath(t, "baseline-deployment.yaml")

	tests := []struct {
		name       string
		args       []string
		wantFail   bool
		diagnostic string
	}{
		{
			name: "multiple base values in order",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", base1, "--base-values", base2,
				"--values", overlay, "--reference", referencePath,
			},
		},
		{
			name: "reversed base values order fails with image diff",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", base2, "--base-values", base1,
				"--values", overlay, "--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "spec.template.spec.containers[0].image",
		},
		{
			name: "extra resource from base fails when not disabled",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", baseWithService,
				"--values", overlay, "--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "unexpected resource",
		},
		{
			name: "extra resource disabled in overlay passes",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", baseWithService,
				"--values", overlayDisableSvc, "--reference", referencePath,
			},
		},
		{
			name: "missing base values file fails",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", filepath.Join(dir, "missing.yaml"),
				"--values", overlay, "--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "read base values",
		},
		{
			name: "malformed base values file fails",
			args: []string{
				"verify", "--release-name", "prototype",
				"--base-values", malformed,
				"--values", overlay, "--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "parse base values #1",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), test.args, &stdout, &stderr)
			if (code != 0) != test.wantFail || stdout.Len() != 0 {
				t.Fatalf("unexpected result (wantFail=%v): exit %d, stdout %q, stderr %q", test.wantFail, code, stdout.String(), stderr.String())
			}
			if test.diagnostic != "" && !strings.Contains(stderr.String(), test.diagnostic) {
				t.Fatalf("expected stderr to contain %q, got %q", test.diagnostic, stderr.String())
			}
		})
	}
}

func TestConvertCommandWithBaseValues(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	base1 := writeFile("base1.yaml", "defaultImage: nginx\ndefaultImageTag: \"1.26.0\"\n")
	base2 := writeFile("base2.yaml", "defaultImageTag: \"1.27.5\"\n")
	baseWithService := writeFile("base-svc.yaml", `defaultImage: nginx
defaultImageTag: "1.27.5"
services:
  api:
    ports:
      - port: 80
        targetPort: 8080
`)
	referencePath := testDataPath(t, "baseline-deployment.yaml")

	t.Run("convert with multiple base values prunes covered fields and verifies", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{
			"convert", "--release-name", "prototype",
			"--base-values", base1, "--base-values", base2,
			referencePath,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr.String())
		}
		out := stdout.String()
		if strings.Contains(out, "image:") || strings.Contains(out, "imageTag:") || strings.Contains(out, "releasePrefix:") {
			t.Fatalf("expected covered fields to be pruned:\n%s", out)
		}
		overlayPath := writeFile("converted-ordered.yaml", out)
		var vOut, vErr bytes.Buffer
		vCode := run(context.Background(), []string{
			"verify", "--release-name", "prototype",
			"--base-values", base1, "--base-values", base2,
			"--values", overlayPath, "--reference", referencePath,
		}, &vOut, &vErr)
		if vCode != 0 || vOut.Len() != 0 {
			t.Fatalf("verify of converted overlay failed: exit %d, stdout %q, stderr %q", vCode, vOut.String(), vErr.String())
		}
	})

	t.Run("convert with reversed base values retains overridden imageTag", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{
			"convert", "--release-name", "prototype",
			"--base-values", base2, "--base-values", base1,
			referencePath,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "imageTag: 1.27.5") && !strings.Contains(out, `imageTag: "1.27.5"`) {
			t.Fatalf("expected imageTag to remain in overlay:\n%s", out)
		}
	})

	t.Run("convert disables extraneous base service", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{
			"convert", "--release-name", "prototype",
			"--base-values", baseWithService,
			referencePath,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "disabled: true") {
			t.Fatalf("expected disabled: true for extra service:\n%s", out)
		}
	})

	t.Run("convert rejects missing base values file", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{
			"convert", "--release-name", "prototype",
			"--base-values", filepath.Join(dir, "missing.yaml"),
			referencePath,
		}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "read base values") {
			t.Fatalf("expected missing base values error: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})

	t.Run("convert rejects unprefixed deployment without base releasePrefix", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		data, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		path := writeFile("unprefixed.yaml", string(data))
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{
			"convert", "--release-name", "prototype",
			path,
		}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "effective NXS naming prefix") {
			t.Fatalf("expected naming prefix error: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})
}

func TestUnsupportedChartVersion(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			args := []string{command, "--chart-source", "oci://registry.example.com/charts/nxs-universal-chart:3.1.0", "--release-name", "prototype"}
			if command == "convert" {
				args = append(args, testDataPath(t, "baseline-deployment.yaml"))
			} else {
				args = append(args, "--values", "values.yaml", "--reference", "deployment.yaml")
			}
			code := run(context.Background(), args, &stdout, &stderr)
			if code == 0 || stdout.Len() != 0 {
				t.Fatalf("expected nonzero exit: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stderr.String(), "unsupported chart version") || !strings.Contains(stderr.String(), "3.1.0") {
				t.Fatalf("unexpected diagnostic: %s", stderr.String())
			}
		})
	}
}

func TestCommandsAcceptChartSourceSyntax(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		for _, source := range []string{
			"oci://registry.example.com/charts/nxs-universal-chart",
			"oci://registry.example.com/charts/nxs-universal-chart:3.2.5",
		} {
			t.Run(command+" "+source, func(t *testing.T) {
				t.Parallel()
				args := []string{command, "--chart-source", source, "--release-name", "prototype"}
				expectedDiagnostic := "read input"
				if command == "convert" {
					args = append(args, "missing-deployment.yaml")
				} else {
					args = append(args, "--values", "missing-values.yaml", "--reference", "missing-deployment.yaml")
					expectedDiagnostic = "read values"
				}
				var stdout, stderr bytes.Buffer
				code := run(context.Background(), args, &stdout, &stderr)
				if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), expectedDiagnostic) {
					t.Fatalf("valid chart source was not accepted: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
				}
			})
		}
	}
}

func TestCommandsRejectEmptyChartSource(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			args := []string{command, "--chart-source", "", "--release-name", "prototype"}
			if command == "convert" {
				args = append(args, "deployment.yaml")
			} else {
				args = append(args, "--values", "values.yaml", "--reference", "deployment.yaml")
			}
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), args, &stdout, &stderr)
			if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "chart source must not be empty") {
				t.Fatalf("expected empty chart source rejection: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestCommandsChartRetrievalFailure(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(nil)
	source := "oci://" + strings.TrimPrefix(server.URL, "http://") + "/charts/nxs-universal-chart"
	server.Close()

	for _, command := range []string{"convert", "verify"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			args := []string{command, "--chart-source", source, "--release-name", "prototype"}
			if command == "convert" {
				args = append(args, testDataPath(t, "baseline-deployment.yaml"))
			} else {
				args = append(args, "--values", testDataPath(t, "baseline-values.yaml"), "--reference", testDataPath(t, "baseline-deployment.yaml"))
			}
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), args, &stdout, &stderr)
			if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "retrieve chart") {
				t.Fatalf("expected chart retrieval failure: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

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

	command = exec.Command(binary, "convert", "--release-name", "prototype", variantPath)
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
	input, err := helmorph.ReadSingleDeployment(inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	renderedYAML, err := helmorph.Render(loaded, values, "prototype", "default")
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := helmorph.DecodeResources(renderedYAML)
	if err != nil {
		t.Fatal(err)
	}
	if err := helmorph.Verify(input, rendered); err != nil {
		t.Fatalf("CLI emitted unverified values: %v", err)
	}
}

func readBaseline(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	data, err := os.ReadFile(testDataPath(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := helmorph.ReadSingleDeployment(data)
	if err != nil {
		t.Fatal(err)
	}
	return baseline
}

func testDataPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}
