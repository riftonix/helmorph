package convert

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v3/pkg/chart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	testReleaseName = "prototype"
	testNamespace   = "default"
)

func testDataPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", name)
}

func readTestData(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(testDataPath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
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

func loadTestChart(t *testing.T) *chart.Chart {
	t.Helper()
	loaded, err := LoadChart(testChartArchive(t))
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func readBaseline(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	baseline, err := ReadSingleDeployment(readTestData(t, "baseline-deployment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return baseline
}

func TestRenderBaseline(t *testing.T) {
	renderedYAML, err := Render(loadTestChart(t), readTestData(t, "baseline-values.yaml"), testReleaseName, testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := DecodeResources(renderedYAML)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 1 {
		t.Fatalf("expected exactly one rendered resource, got %d", len(rendered))
	}
	if err := Verify(readBaseline(t), rendered); err != nil {
		t.Fatalf("hand-written values do not reproduce baseline: %v", err)
	}

	replicas, found, err := unstructured.NestedInt64(rendered[0].Object, "spec", "replicas")
	if err != nil || !found || replicas != 3 {
		t.Fatalf("expected 3 replicas, got %d, found %v, err %v", replicas, found, err)
	}
	containers, found, err := unstructured.NestedSlice(rendered[0].Object, "spec", "template", "spec", "containers")
	if err != nil || !found || len(containers) != 1 {
		t.Fatalf("expected one container, found %v, len %d, err %v", found, len(containers), err)
	}
	container := containers[0].(map[string]any)
	if container["name"] != "app" || container["image"] != "nginx:1.27.5" {
		t.Fatalf("unexpected container: %#v", container)
	}
}

func TestRenderValidatesSchema(t *testing.T) {
	_, err := Render(loadTestChart(t), []byte("deployments: []\n"), testReleaseName, testNamespace)
	if err == nil {
		t.Fatal("expected schema validation to reject deployments list")
	}
	if !strings.Contains(err.Error(), "schema") {
		t.Fatalf("expected schema diagnostic, got %v", err)
	}
}
