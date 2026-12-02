package convert

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestConvertBaseline(t *testing.T) {
	valuesYAML, err := Convert(testChartArchive(t), readTestData(t, "baseline-deployment.yaml"), testReleaseName)
	if err != nil {
		t.Fatal(err)
	}

	values := decodeValues(t, valuesYAML)
	if _, found := values.Object["extraDeploy"]; found {
		t.Fatal("converted values must not contain extraDeploy")
	}
	if got := values.Object["releasePrefix"]; got != "-" {
		t.Fatalf("unexpected releasePrefix: %#v", got)
	}
	deployment, found, err := unstructured.NestedMap(values.Object, "deployments", "web")
	if err != nil || !found {
		t.Fatalf("missing native deployments.web entry: found %v, err %v", found, err)
	}
	replicas, found, err := unstructured.NestedFloat64(deployment, "replicas")
	if err != nil || !found || replicas != 3 {
		t.Fatalf("expected 3 native replicas, got %v, found %v, err %v", replicas, found, err)
	}
	container, found, err := unstructured.NestedMap(deployment, "containers", "app")
	if err != nil || !found {
		t.Fatalf("missing native app container: found %v, err %v", found, err)
	}
	if container["image"] != "nginx" || container["imageTag"] != "1.27.5" {
		t.Fatalf("unexpected native container: %#v", container)
	}
}

func TestReadSingleDeploymentRejectsUnsupportedInput(t *testing.T) {
	service := []byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n")
	tests := []struct {
		name     string
		manifest []byte
		contains string
	}{
		{name: "different kind", manifest: service, contains: "expected apps/v1 Deployment"},
		{name: "multiple resources", manifest: append(readTestData(t, "baseline-deployment.yaml"), append([]byte("---\n"), service...)...), contains: "exactly one resource"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ReadSingleDeployment(test.manifest)
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("expected error containing %q, got %v", test.contains, err)
			}
		})
	}
}

func TestConvertIgnoresKeyOrderAndTopLevelStatus(t *testing.T) {
	baselineValues, err := Convert(testChartArchive(t), readTestData(t, "baseline-deployment.yaml"), testReleaseName)
	if err != nil {
		t.Fatal(err)
	}

	variant := readBaseline(t).DeepCopy()
	variant.Object["status"] = map[string]any{"readyReplicas": int64(3)}
	variantYAML, err := yaml.Marshal(variant.Object)
	if err != nil {
		t.Fatal(err)
	}
	variantValues, err := Convert(testChartArchive(t), variantYAML, testReleaseName)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(variantValues, baselineValues) {
		t.Fatalf("expected equivalent values, got:\n%s\nwant:\n%s", variantValues, baselineValues)
	}
}

func TestConvertRejectsChangedSelector(t *testing.T) {
	variant := readBaseline(t).DeepCopy()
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

	_, err = Convert(testChartArchive(t), variantYAML, testReleaseName)
	if err == nil || !strings.Contains(err.Error(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector field path, got %v", err)
	}
}

func TestConvertRejectsMissingField(t *testing.T) {
	variant := readBaseline(t).DeepCopy()
	unstructured.RemoveNestedField(variant.Object, "spec", "progressDeadlineSeconds")
	variantYAML, err := yaml.Marshal(variant.Object)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Convert(testChartArchive(t), variantYAML, testReleaseName)
	if err == nil || !strings.Contains(err.Error(), "spec.progressDeadlineSeconds") {
		t.Fatalf("expected missing field path, got %v", err)
	}
}

func TestVerifyRejectsExtraResource(t *testing.T) {
	extra := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      "extra",
			"namespace": testNamespace,
		},
	}}
	err := Verify(readBaseline(t), []*unstructured.Unstructured{readBaseline(t), extra})
	if err == nil || !strings.Contains(err.Error(), "unexpected resource") || !strings.Contains(err.Error(), "ConfigMap") || !strings.Contains(err.Error(), "extra") {
		t.Fatalf("expected extra resource identity, got %v", err)
	}
}

func TestVerifyValuesAcceptsMultipleContainers(t *testing.T) {
	chartPath := testChartArchive(t)
	values := append(readTestData(t, "baseline-values.yaml"), []byte("      sidecar:\n        image: nginx\n        imageTag: 1.27.5\n")...)
	reference, err := Render(loadTestChart(t), values, testReleaseName, testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSingleDeployment(reference); err == nil || !strings.Contains(err.Error(), "exactly one container") {
		t.Fatalf("expected the rendered reference to exceed the conversion container limit, got %v", err)
	}
	if err := VerifyValues(chartPath, values, reference, testReleaseName); err != nil {
		t.Fatalf("verify values with multiple containers: %v", err)
	}
}

func TestVerifyPreservesListOrder(t *testing.T) {
	expected := readBaseline(t)
	actual := expected.DeepCopy()
	containers, found, err := unstructured.NestedSlice(actual.Object, "spec", "template", "spec", "containers")
	if err != nil || !found {
		t.Fatalf("read containers: found %v, err %v", found, err)
	}
	containers[0].(map[string]any)["args"] = []any{"first", "second"}
	if err := unstructured.SetNestedSlice(expected.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		t.Fatal(err)
	}
	containers[0].(map[string]any)["args"] = []any{"second", "first"}
	if err := unstructured.SetNestedSlice(actual.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		t.Fatal(err)
	}
	err = Verify(expected, []*unstructured.Unstructured{actual})
	if err == nil || !strings.Contains(err.Error(), "spec.template.spec.containers[0].args[0]") {
		t.Fatalf("expected list item path, got %v", err)
	}
}

func decodeValues(t *testing.T, data []byte) *unstructured.Unstructured {
	t.Helper()
	jsonData, err := yaml.YAMLToJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(jsonData, &object); err != nil {
		t.Fatal(err)
	}
	return &unstructured.Unstructured{Object: object}
}
