package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/ocichart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func runCLI(args []string, stdin io.Reader) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, stdin, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestConvertHelp(t *testing.T) {
	t.Parallel()

	code, help, stderr := runCLI([]string{"convert", "--help"}, nil)
	if code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr)
	}
	for _, expected := range []string{"--chart-source", ":" + ocichart.SupportedChartVersion, "--release-name", "--namespace", "--base-values", "--strict", "manifest.yaml", "stdout", "cached"} {
		if !strings.Contains(help, expected) {
			t.Errorf("help does not document %q:\n%s", expected, help)
		}
	}
	if strings.Contains(help, "--chart ") {
		t.Errorf("help still documents removed --chart flag:\n%s", help)
	}
}

func TestVerifyArguments(t *testing.T) {
	t.Parallel()

	code, help, stderr := runCLI([]string{"verify", "--help"}, nil)
	if code != 0 {
		t.Fatalf("help exited with %d: %s", code, stderr)
	}
	for _, expected := range []string{"<values.yaml>", "--chart-source", ":" + ocichart.SupportedChartVersion, "--release-name", "--namespace", "--base-values", "--reference"} {
		if !strings.Contains(help, expected) {
			t.Errorf("verify help does not document %q:\n%s", expected, help)
		}
	}
	for _, removed := range []string{"--chart ", "--values"} {
		if strings.Contains(help, removed) {
			t.Errorf("verify help still documents removed %q:\n%s", removed, help)
		}
	}

	t.Run("missing positional values file", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := runCLI([]string{"verify", "--reference", "deployment.yaml"}, nil)
		if code == 0 || stdout != "" || !strings.Contains(stderr, "accepts 1 arg") {
			t.Fatalf("expected missing positional arg error: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})

	t.Run("extra positional argument", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := runCLI([]string{"verify", "values.yaml", "extra.yaml", "--reference", "deployment.yaml"}, nil)
		if code == 0 || stdout != "" || !strings.Contains(stderr, "accepts 1 arg") {
			t.Fatalf("expected extra positional arg rejection: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
}

func TestCommandsRejectRemovedFlags(t *testing.T) {
	t.Parallel()

	cases := []struct {
		command string
		flag    string
	}{
		{command: "convert", flag: "--chart"},
		{command: "verify", flag: "--chart"},
		{command: "verify", flag: "--values"},
	}

	for _, tc := range cases {
		t.Run(tc.command+" "+tc.flag, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runCLI([]string{tc.command, tc.flag, "value"}, nil)
			if code == 0 || stdout != "" || !strings.Contains(stderr, "unknown flag: "+tc.flag) {
				t.Fatalf("expected unknown flag rejection for %s: exit %d, stdout %q, stderr %q", tc.flag, code, stdout, stderr)
			}
		})
	}
}

func TestInteractiveTerminalRejection(t *testing.T) {
	t.Parallel()

	alwaysTTY := func(io.Reader) bool { return true }

	t.Run("convert with no path and tty stdin", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := runWithTTYCheck(context.Background(), []string{"convert"}, strings.NewReader(""), &stdout, &stderr, alwaysTTY)
		if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "manifest input required") {
			t.Fatalf("expected tty rejection: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})

	t.Run("verify with no --reference and tty stdin", func(t *testing.T) {
		t.Parallel()
		valuesPath := testDataPath(t, "baseline-values.yaml")
		var stdout, stderr bytes.Buffer
		code := runWithTTYCheck(context.Background(), []string{"verify", valuesPath}, strings.NewReader(""), &stdout, &stderr, alwaysTTY)
		if code == 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "reference input required") {
			t.Fatalf("expected tty rejection: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})
}

func TestStdinAndHelmGetAll(t *testing.T) {
	t.Parallel()

	baselineBytes, err := os.ReadFile(testDataPath(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	valuesPath := testDataPath(t, "baseline-values.yaml")

	t.Run("convert from stdin without file argument infers release name", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := runCLI([]string{"convert"}, bytes.NewReader(baselineBytes))
		if code != 0 {
			t.Fatalf("convert from stdin failed: exit %d, stderr %q", code, stderr)
		}
		if !strings.Contains(stdout, "deployments:") {
			t.Fatalf("expected deployments output, got:\n%s", stdout)
		}
		if !strings.Contains(stderr, "inferred --release-name=prototype") {
			t.Fatalf("expected inferred release name diagnostic on stderr, got %q", stderr)
		}
	})

	t.Run("convert from explicit dash", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := runCLI([]string{"convert", "-"}, bytes.NewReader(baselineBytes))
		if code != 0 || !strings.Contains(stdout, "deployments:") {
			t.Fatalf("convert - failed: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})

	t.Run("convert and verify helm get all dump via stdin without flags", func(t *testing.T) {
		t.Parallel()
		stagingManifest := bytes.Replace(baselineBytes, []byte("  namespace: default\n"), nil, 1)
		helmGetAllDump := "NAME: prototype\nLAST DEPLOYED: Wed Dec  9 12:00:00 2026\nNAMESPACE: staging\nSTATUS: deployed\nREVISION: 1\nUSER-SUPPLIED VALUES:\nfoo: bar\n\nCOMPUTED VALUES:\nfoo: bar\n\nHOOKS:\n\nMANIFEST:\n---\n" + string(stagingManifest) + "\nNOTES:\nDeployed!\n"

		code, stdout, stderr := runCLI([]string{"convert"}, strings.NewReader(helmGetAllDump))
		if code != 0 {
			t.Fatalf("convert helm get all failed: exit %d, stderr %q", code, stderr)
		}
		if strings.Contains(stdout, "namespace:") || strings.Contains(stdout, "staging") {
			t.Fatalf("native values must not emit namespace:\n%s", stdout)
		}
		if !strings.Contains(stderr, "inferred --release-name=prototype") {
			t.Fatalf("expected inferred release name on stderr, got %q", stderr)
		}

		convertedPath := filepath.Join(t.TempDir(), "values.yaml")
		if err := os.WriteFile(convertedPath, []byte(stdout), 0o600); err != nil {
			t.Fatal(err)
		}

		vCode, vOut, vErr := runCLI([]string{"verify", convertedPath}, strings.NewReader(helmGetAllDump))
		if vCode != 0 || vOut != "" {
			t.Fatalf("verify from stdin failed: exit %d, stdout %q, stderr %q", vCode, vOut, vErr)
		}
		if !strings.Contains(vErr, "inferred --release-name=prototype") {
			t.Fatalf("expected inferred release name on verify stderr, got %q", vErr)
		}

		vCode, vOut, vErr = runCLI([]string{"verify", valuesPath, "--reference", "-"}, strings.NewReader(helmGetAllDump))
		if vCode != 0 || vOut != "" {
			t.Fatalf("verify --reference - failed: exit %d, stdout %q, stderr %q", vCode, vOut, vErr)
		}
	})

	t.Run("explicit --namespace renders internal namespace without writing to values", func(t *testing.T) {
		t.Parallel()
		noNSManifest := bytes.Replace(baselineBytes, []byte("  namespace: default\n"), nil, 1)
		code, stdout, stderr := runCLI([]string{"convert", "--release-name", "prototype", "--namespace", "qa03"}, bytes.NewReader(noNSManifest))
		if code != 0 || !strings.Contains(stdout, "deployments:") {
			t.Fatalf("convert --namespace failed: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		if strings.Contains(stdout, "qa03") {
			t.Fatalf("namespace must not appear in generated values:\n%s", stdout)
		}
		vCode, vOut, vErr := runCLI([]string{"verify", valuesPath, "--release-name", "prototype", "--namespace", "qa03"}, bytes.NewReader(noNSManifest))
		if vCode != 0 || vOut != "" {
			t.Fatalf("verify --namespace failed: exit %d, stdout %q, stderr %q", vCode, vOut, vErr)
		}
	})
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
				code, stdout, stderr := runCLI([]string{"convert", "--release-name", "prototype", manifestPath}, nil)
				if code != 0 || !strings.Contains(stdout, "deployments:") {
					t.Fatalf("expected native values: exit %d, stdout %q, stderr %q", code, stdout, stderr)
				}
			})
			t.Run("verify", func(t *testing.T) {
				code, stdout, stderr := runCLI([]string{"verify", valuesPath, "--release-name", "prototype", "--reference", manifestPath}, nil)
				if code != 0 || stdout != "" {
					t.Fatalf("expected a match: exit %d, stdout %q, stderr %q", code, stdout, stderr)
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
			code, stdout, stderr := runCLI([]string{
				"verify", selectedValues, "--release-name", "prototype",
				"--reference", testDataPath(t, "baseline-deployment.yaml"),
			}, nil)
			if (code != 0) != test.wantFail || stdout != "" {
				t.Fatalf("unexpected result (wantFail=%v): exit %d, stdout %q, stderr %q", test.wantFail, code, stdout, stderr)
			}
			if test.diagnostic != "" && !strings.Contains(stderr, test.diagnostic) {
				t.Fatalf("expected stderr to contain %q, got %q", test.diagnostic, stderr)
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
				"verify", overlay, "--release-name", "prototype",
				"--base-values", base1, "--base-values", base2,
				"--reference", referencePath,
			},
		},
		{
			name: "reversed base values order fails with image diff",
			args: []string{
				"verify", overlay, "--release-name", "prototype",
				"--base-values", base2, "--base-values", base1,
				"--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "spec.template.spec.containers[0].image",
		},
		{
			name: "extra resource from base fails when not disabled",
			args: []string{
				"verify", overlay, "--release-name", "prototype",
				"--base-values", baseWithService,
				"--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "unexpected resource",
		},
		{
			name: "extra resource disabled in overlay passes",
			args: []string{
				"verify", overlayDisableSvc, "--release-name", "prototype",
				"--base-values", baseWithService,
				"--reference", referencePath,
			},
		},
		{
			name: "missing base values file fails",
			args: []string{
				"verify", overlay, "--release-name", "prototype",
				"--base-values", filepath.Join(dir, "missing.yaml"),
				"--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "read base values",
		},
		{
			name: "malformed base values file fails",
			args: []string{
				"verify", overlay, "--release-name", "prototype",
				"--base-values", malformed,
				"--reference", referencePath,
			},
			wantFail:   true,
			diagnostic: "parse base values #1",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runCLI(test.args, nil)
			if (code != 0) != test.wantFail || stdout != "" {
				t.Fatalf("unexpected result (wantFail=%v): exit %d, stdout %q, stderr %q", test.wantFail, code, stdout, stderr)
			}
			if test.diagnostic != "" && !strings.Contains(stderr, test.diagnostic) {
				t.Fatalf("expected stderr to contain %q, got %q", test.diagnostic, stderr)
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
		code, out, stderr := runCLI([]string{
			"convert", "--release-name", "prototype",
			"--base-values", base1, "--base-values", base2,
			referencePath,
		}, nil)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr)
		}
		if strings.Contains(out, "image:") || strings.Contains(out, "imageTag:") || strings.Contains(out, "releasePrefix:") {
			t.Fatalf("expected covered fields to be pruned:\n%s", out)
		}
		overlayPath := writeFile("converted-ordered.yaml", out)
		vCode, vOut, vErr := runCLI([]string{
			"verify", overlayPath, "--release-name", "prototype",
			"--base-values", base1, "--base-values", base2,
			"--reference", referencePath,
		}, nil)
		if vCode != 0 || vOut != "" {
			t.Fatalf("verify of converted overlay failed: exit %d, stdout %q, stderr %q", vCode, vOut, vErr)
		}
	})

	t.Run("convert with reversed base values retains overridden imageTag", func(t *testing.T) {
		t.Parallel()
		code, out, stderr := runCLI([]string{
			"convert", "--release-name", "prototype",
			"--base-values", base2, "--base-values", base1,
			referencePath,
		}, nil)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr)
		}
		if !strings.Contains(out, "imageTag: 1.27.5") && !strings.Contains(out, `imageTag: "1.27.5"`) {
			t.Fatalf("expected imageTag to remain in overlay:\n%s", out)
		}
	})

	t.Run("convert disables extraneous base service", func(t *testing.T) {
		t.Parallel()
		code, out, stderr := runCLI([]string{
			"convert", "--release-name", "prototype",
			"--base-values", baseWithService,
			referencePath,
		}, nil)
		if code != 0 {
			t.Fatalf("convert failed: exit %d, stderr %q", code, stderr)
		}
		if !strings.Contains(out, "disabled: true") {
			t.Fatalf("expected disabled: true for extra service:\n%s", out)
		}
	})

	t.Run("convert rejects missing base values file", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := runCLI([]string{
			"convert", "--release-name", "prototype",
			"--base-values", filepath.Join(dir, "missing.yaml"),
			referencePath,
		}, nil)
		if code == 0 || stdout != "" || !strings.Contains(stderr, "read base values") {
			t.Fatalf("expected missing base values error: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})

	t.Run("convert falls back to releasePrefix dash for unprefixed deployment without base", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		data, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		path := writeFile("unprefixed.yaml", string(data))
		code, stdout, stderr := runCLI([]string{
			"convert", "--release-name", "prototype",
			path,
		}, nil)
		if code != 0 || (!strings.Contains(stdout, `releasePrefix: "-"`) && !strings.Contains(stdout, `releasePrefix: '-'`)) {
			t.Fatalf("expected releasePrefix '-' fallback: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})

	t.Run("convert --strict rejects unprefixed deployment when base sets releasePrefix", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		data, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		path := writeFile("unprefixed-strict.yaml", string(data))
		prodBase := writeFile("prod-prefix.yaml", "releasePrefix: prod\n")
		code, stdout, stderr := runCLI([]string{
			"convert", "--strict", "--release-name", "prototype",
			"--base-values", prodBase,
			path,
		}, nil)
		if code == 0 || stdout != "" || !strings.Contains(stderr, "effective NXS naming prefix") {
			t.Fatalf("expected strict naming prefix error: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
}

func TestUnsupportedChartVersion(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			args := []string{command, "--chart-source", "oci://registry.example.com/charts/nxs-universal-chart:3.2.5", "--release-name", "prototype"}
			if command == "convert" {
				args = append(args, testDataPath(t, "baseline-deployment.yaml"))
			} else {
				args = append(args, "values.yaml", "--reference", "deployment.yaml")
			}
			code, stdout, stderr := runCLI(args, nil)
			if code == 0 || stdout != "" {
				t.Fatalf("expected nonzero exit: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if !strings.Contains(stderr, "unsupported chart version") || !strings.Contains(stderr, "3.2.5") {
				t.Fatalf("unexpected diagnostic: %s", stderr)
			}
		})
	}
}

func TestCommandsAcceptChartSourceSyntax(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"convert", "verify"} {
		for _, source := range []string{
			"oci://registry.example.com/charts/nxs-universal-chart",
			"oci://registry.example.com/charts/nxs-universal-chart:" + ocichart.SupportedChartVersion,
		} {
			t.Run(command+" "+source, func(t *testing.T) {
				t.Parallel()
				args := []string{command, "--chart-source", source, "--release-name", "prototype"}
				expectedDiagnostic := "read input"
				if command == "convert" {
					args = append(args, "missing-deployment.yaml")
				} else {
					args = append(args, "missing-values.yaml", "--reference", "missing-deployment.yaml")
					expectedDiagnostic = "read values"
				}
				code, stdout, stderr := runCLI(args, nil)
				if code == 0 || stdout != "" || !strings.Contains(stderr, expectedDiagnostic) {
					t.Fatalf("valid chart source was not accepted: exit %d, stdout %q, stderr %q", code, stdout, stderr)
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
				args = append(args, "values.yaml", "--reference", "deployment.yaml")
			}
			code, stdout, stderr := runCLI(args, nil)
			if code == 0 || stdout != "" || !strings.Contains(stderr, "chart source must not be empty") {
				t.Fatalf("expected empty chart source rejection: exit %d, stdout %q, stderr %q", code, stdout, stderr)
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
				args = append(args, testDataPath(t, "baseline-values.yaml"), "--reference", testDataPath(t, "baseline-deployment.yaml"))
			}
			code, stdout, stderr := runCLI(args, nil)
			if code == 0 || stdout != "" || !strings.Contains(stderr, "retrieve chart") {
				t.Fatalf("expected chart retrieval failure: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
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

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestBasifyCLI(t *testing.T) {
	t.Parallel()

	writeFile := func(t *testing.T, dir, name, body string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("help and argument validation", func(t *testing.T) {
		t.Parallel()
		code, help, stderr := runCLI([]string{"basify", "--help"}, nil)
		if code != 0 || !strings.Contains(help, "--rewrite") || !strings.Contains(help, "<values1.yaml>") {
			t.Fatalf("unexpected basify help: exit %d, stderr %q\n%s", code, stderr, help)
		}

		dir := t.TempDir()
		a := writeFile(t, dir, "a.yaml", "a: 1\n", 0o600)
		linkA := filepath.Join(dir, "link-a.yaml")
		if err := os.Symlink(a, linkA); err != nil {
			t.Fatal(err)
		}
		bad := writeFile(t, dir, "bad.yaml", "a: [broken\n", 0o600)

		errCases := []struct {
			name    string
			args    []string
			wantErr string
		}{
			{name: "zero args", args: []string{"basify"}, wantErr: "requires at least 2 arg"},
			{name: "one arg", args: []string{"basify", a}, wantErr: "requires at least 2 arg"},
			{name: "duplicate path", args: []string{"basify", a, a}, wantErr: "duplicate input file"},
			{name: "duplicate relative alias", args: []string{"basify", a, filepath.Join(dir, ".", "a.yaml")}, wantErr: "duplicate input file"},
			{name: "duplicate symlink", args: []string{"basify", a, linkA}, wantErr: "duplicate input file"},
			{name: "directory input", args: []string{"basify", a, dir}, wantErr: "is a directory"},
			{name: "malformed yaml", args: []string{"basify", a, bad}, wantErr: "parse values #2"},
		}
		for _, tc := range errCases {
			code, stdout, stderr := runCLI(tc.args, nil)
			if code == 0 || stdout != "" || !strings.Contains(stderr, tc.wantErr) {
				t.Fatalf("%s: expected error %q, got exit %d stdout=%q stderr=%q", tc.name, tc.wantErr, code, stdout, stderr)
			}
		}
	})

	t.Run("default read-only mode leaves inputs untouched", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		origA := "foo: bar\nimg: a\n"
		origB := "foo: bar\nimg: b\n"
		origC := "foo: baz\nimg: c\n"
		a := writeFile(t, dir, "a.yaml", origA, 0o640)
		b := writeFile(t, dir, "b.yaml", origB, 0o640)
		c := writeFile(t, dir, "c.yaml", origC, 0o640)

		code, stdout, stderr := runCLI([]string{"basify", a, b, c}, nil)
		if code != 0 || stderr != "" || stdout != "foo: bar\n" {
			t.Fatalf("unexpected basify result: exit %d stdout=%q stderr=%q", code, stdout, stderr)
		}
		for path, want := range map[string]string{a: origA, b: origB, c: origC} {
			got, _ := os.ReadFile(path)
			if string(got) != want {
				t.Fatalf("%s modified in read-only mode: got %q, want %q", path, got, want)
			}
		}
	})

	t.Run("rewrite mode strips common keys collapses empty maps and preserves permissions", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		a := writeFile(t, dir, "a.yaml", "deployments:\n  web:\n    replicas: 3\n    image: a\n", 0o640)
		b := writeFile(t, dir, "b.yaml", "deployments:\n  web:\n    replicas: 3\n    image: b\n", 0o640)
		c := writeFile(t, dir, "c.yaml", "deployments:\n  web:\n    replicas: 5\n    image: c\n", 0o640)

		code, stdout, stderr := runCLI([]string{"basify", "--rewrite", a, b, c}, nil)
		if code != 0 || stderr != "" || stdout != "deployments:\n  web:\n    replicas: 3\n" {
			t.Fatalf("unexpected basify --rewrite result: exit %d stdout=%q stderr=%q", code, stdout, stderr)
		}
		wantFiles := map[string]string{
			a: "deployments:\n  web:\n    image: a\n",
			b: "deployments:\n  web:\n    image: b\n",
			c: "deployments:\n  web:\n    image: c\n    replicas: 5\n",
		}
		for path, want := range wantFiles {
			got, _ := os.ReadFile(path)
			if string(got) != want {
				t.Fatalf("%s mismatch:\ngot:\n%s\nwant:\n%s", path, got, want)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0o640 {
				t.Fatalf("%s mode = %v (err=%v), want 0640", path, info.Mode().Perm(), err)
			}
		}
	})

	t.Run("rewrite writes empty mapping for identical files and skips rewrite on stdout error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		a := writeFile(t, dir, "a.yaml", "foo: bar\n", 0o600)
		b := writeFile(t, dir, "b.yaml", "foo: bar\n", 0o600)

		var stderr bytes.Buffer
		code := Run(context.Background(), []string{"basify", "--rewrite", a, b}, nil, failingWriter{}, &stderr)
		if code == 0 || !strings.Contains(stderr.String(), "write base values") {
			t.Fatalf("expected stdout write failure, got exit %d stderr=%q", code, stderr.String())
		}
		if got, _ := os.ReadFile(a); string(got) != "foo: bar\n" {
			t.Fatalf("input file was modified after stdout write failure: %q", got)
		}

		code, stdout, stderrStr := runCLI([]string{"basify", "--rewrite", a, b}, nil)
		if code != 0 || stderrStr != "" || stdout != "foo: bar\n" {
			t.Fatalf("unexpected basify --rewrite identical result: exit %d stdout=%q stderr=%q", code, stdout, stderrStr)
		}
		for _, p := range []string{a, b} {
			if got, _ := os.ReadFile(p); string(got) != "{}\n" {
				t.Fatalf("%s = %q, want \"{}\n\"", p, got)
			}
		}
	})
}
