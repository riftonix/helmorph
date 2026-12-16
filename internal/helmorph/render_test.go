package helmorph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/ocichart"
	chart "helm.sh/helm/v4/pkg/chart/v2"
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

func loadTestChart(t *testing.T) *chart.Chart {
	t.Helper()
	loaded, err := ocichart.DefaultLoader().Load(context.Background(), ocichart.Source{})
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func readBaseline(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	resources, err := manifest.Decode(readTestData(t, "baseline-deployment.yaml"))
	if err != nil || len(resources) != 1 {
		t.Fatalf("decode baseline deployment: len=%d err=%v", len(resources), err)
	}
	return resources[0]
}

func TestRenderBaseline(t *testing.T) {
	t.Parallel()

	renderedYAML, err := Render(loadTestChart(t), readTestData(t, "baseline-values.yaml"), testReleaseName, testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 1 {
		t.Fatalf("expected exactly one rendered resource, got %d", len(rendered))
	}
	if err := manifest.VerifySet([]*unstructured.Unstructured{readBaseline(t)}, rendered, testNamespace).Err(); err != nil {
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
	t.Parallel()

	_, err := Render(loadTestChart(t), []byte("deployments: []\n"), testReleaseName, testNamespace)
	if err == nil {
		t.Fatal("expected schema validation to reject deployments list")
	}
	if !strings.Contains(err.Error(), "schema") {
		t.Fatalf("expected schema diagnostic, got %v", err)
	}
}

func TestRenderHonorsSubchartCondition(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)

	tests := []struct {
		name      string
		values    string
		wantCount int
	}{
		{
			name: "omitted enabled keeps subchart disabled",
			values: `nuc-native-gateway:
  httpRoutes:
    payments-api:
      spec:
        hostnames:
          - api.example.com
`,
			wantCount: 0,
		},
		{
			name: "explicit enabled false disables subchart",
			values: `nuc-native-gateway:
  enabled: false
  httpRoutes:
    payments-api:
      spec:
        hostnames:
          - api.example.com
`,
			wantCount: 0,
		},
		{
			name: "explicit enabled true renders subchart HTTPRoute",
			values: `nuc-native-gateway:
  enabled: true
  httpRoutes:
    payments-api:
      spec:
        hostnames:
          - api.example.com
`,
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			renderedYAML, err := Render(loaded, []byte(tc.values), testReleaseName, testNamespace)
			if err != nil {
				t.Fatalf("Render failed: %v", err)
			}
			rendered, err := manifest.Decode(renderedYAML)
			if err != nil {
				t.Fatalf("decode rendered YAML: %v", err)
			}
			if len(rendered) != tc.wantCount {
				t.Fatalf("expected %d rendered resources, got %d:\n%s", tc.wantCount, len(rendered), renderedYAML)
			}
			if tc.wantCount == 1 {
				if rendered[0].GetKind() != "HTTPRoute" || rendered[0].GetName() != "payments-api" {
					t.Fatalf("unexpected rendered resource: %s/%s", rendered[0].GetKind(), rendered[0].GetName())
				}
			}
		})
	}
}
