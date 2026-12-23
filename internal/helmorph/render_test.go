package helmorph

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/ocichart"
	yamlv3 "go.yaml.in/yaml/v3"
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

func TestRenderChart326Behaviors(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)

	t.Run("family replicas, explicit zero, and HPA omission", func(t *testing.T) {
		t.Parallel()

		values := []byte(`deploymentsGeneral:
  replicas: 2
statefulSetsGeneral:
  replicas: 3
deployments:
  inherited:
    containers:
      app: {image: nginx, imageTag: "1.27.5"}
  zero:
    replicas: 0
    containers:
      app: {image: nginx, imageTag: "1.27.5"}
  scaled:
    containers:
      app: {image: nginx, imageTag: "1.27.5"}
statefulSets:
  db:
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
        ports:
          - name: http
            containerPort: 80
services:
  db:
    clusterIP: None
    ports:
      - name: http
        port: 80
        targetPort: 80
hpas:
  scaled:
    scaleTargetRef:
      apiVersion: apps/v1
      kind: Deployment
      name: scaled
    maxReplicas: 5
    metrics:
      - type: Resource
        resource:
          name: cpu
          target:
            type: Utilization
            averageUtilization: 80
`)
		renderedYAML, err := Render(loaded, values, testReleaseName, testNamespace)
		if err != nil {
			t.Fatalf("Render failed: %v", err)
		}
		resources, err := manifest.Decode(renderedYAML)
		if err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if err := VerifyValues(context.Background(), ocichart.DefaultLoader(), VerifyOptions{
			Values:      values,
			Reference:   renderedYAML,
			ReleaseName: testReleaseName,
			Namespace:   testNamespace,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
		gotReplicas := map[string]any{}
		for _, r := range resources {
			if r.GetKind() == "Deployment" || r.GetKind() == "StatefulSet" {
				val, found, _ := unstructured.NestedInt64(r.Object, "spec", "replicas")
				if found {
					gotReplicas[r.GetKind()+"/"+r.GetName()] = val
				} else {
					gotReplicas[r.GetKind()+"/"+r.GetName()] = nil
				}
			}
		}
		if gotReplicas["Deployment/prototype-inherited"] != int64(2) ||
			gotReplicas["Deployment/prototype-zero"] != int64(0) ||
			gotReplicas["Deployment/prototype-scaled"] != nil ||
			gotReplicas["StatefulSet/prototype-db"] != int64(3) {
			t.Fatalf("unexpected replicas map: %#v", gotReplicas)
		}
	})

	t.Run("wildcard Ingress, derived TLS secret, and templated tolerations", func(t *testing.T) {
		t.Parallel()

		values := []byte(`generic:
  tolerations:
    - key: '{{ printf "%s-pool" .Release.Name }}'
      operator: Equal
      value: general
      effect: NoSchedule
deployments:
  web:
    tolerations:
      - key: '{{ printf "%s-local" .Release.Name }}'
        operator: Exists
    containers:
      app: {image: nginx, imageTag: "1.27.5"}
  inherited-tol:
    containers:
      app: {image: nginx, imageTag: "1.27.5"}
ingresses:
  '{{ printf "%s-wild" .Release.Name }}':
    certManager:
      originalIssuerName: letsencrypt
    hosts:
      - hostname: "*.example.com"
        paths:
          - path: /
            serviceName: web
            servicePort: 80
`)
		renderedYAML, err := Render(loaded, values, testReleaseName, testNamespace)
		if err != nil {
			t.Fatalf("Render failed: %v", err)
		}
		resources, err := manifest.Decode(renderedYAML)
		if err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		var sawIngress, sawLocalTol, sawGenericTol bool
		for _, r := range resources {
			switch r.GetKind() {
			case "Ingress":
				sawIngress = true
				if r.GetName() != "prototype-prototype-wild" {
					t.Fatalf("unexpected Ingress name: %q", r.GetName())
				}
				rules, _, _ := unstructured.NestedSlice(r.Object, "spec", "rules")
				if len(rules) != 1 || rules[0].(map[string]any)["host"] != "*.example.com" {
					t.Fatalf("unexpected wildcard rules: %#v", rules)
				}
				tlsList, _, _ := unstructured.NestedSlice(r.Object, "spec", "tls")
				if len(tlsList) != 1 {
					t.Fatalf("expected TLS entry, got %#v", tlsList)
				}
				if secretName, _ := tlsList[0].(map[string]any)["secretName"].(string); secretName != "prototype-prototype-wild-tls" {
					t.Fatalf("unexpected derived TLS secretName: %q", secretName)
				}
			case "Deployment":
				tols, _, _ := unstructured.NestedSlice(r.Object, "spec", "template", "spec", "tolerations")
				raw, _ := yamlv3.Marshal(tols)
				if r.GetName() == "prototype-web" {
					sawLocalTol = strings.Contains(string(raw), "prototype-local")
				}
				if r.GetName() == "prototype-inherited-tol" {
					sawGenericTol = strings.Contains(string(raw), "prototype-pool")
				}
			}
		}
		if !sawIngress || !sawLocalTol || !sawGenericTol {
			t.Fatalf("missing expected renders: ingress=%v localTol=%v genericTol=%v", sawIngress, sawLocalTol, sawGenericTol)
		}
	})

	t.Run("batch Pod restartPolicy with no duplicate YAML keys", func(t *testing.T) {
		t.Parallel()

		values := []byte(`jobs:
  def:
    containers:
      app: {image: busybox, imageTag: "1.36"}
  explicit:
    restartPolicy: OnFailure
    containers:
      app: {image: busybox, imageTag: "1.36"}
cronJobs:
  nightly:
    schedule: "0 0 * * *"
    containers:
      app: {image: busybox, imageTag: "1.36"}
hooks:
  migrate:
    kind: pre-upgrade
    restartPolicy: OnFailure
    containers:
      app: {image: busybox, imageTag: "1.36"}
`)
		renderedYAML, err := Render(loaded, values, testReleaseName, testNamespace)
		if err != nil {
			t.Fatalf("Render failed: %v", err)
		}
		assertNoDuplicateYAMLKeys(t, renderedYAML)

		resources, err := manifest.Decode(renderedYAML)
		if err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		got := map[string]string{}
		for _, r := range resources {
			path := []string{"spec", "template", "spec", "restartPolicy"}
			if r.GetKind() == "CronJob" {
				path = []string{"spec", "jobTemplate", "spec", "template", "spec", "restartPolicy"}
			}
			pol, _, _ := unstructured.NestedString(r.Object, path...)
			got[r.GetKind()+"/"+r.GetName()] = pol
		}
		want := map[string]string{
			"Job/prototype-def":         "Never",
			"Job/prototype-explicit":    "OnFailure",
			"CronJob/prototype-nightly": "Never",
			"Job/prototype-migrate":     "OnFailure",
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("restartPolicy for %s = %q, want %q (all: %#v)", k, got[k], v, got)
			}
		}
	})
}

func assertNoDuplicateYAMLKeys(t *testing.T, raw []byte) {
	t.Helper()
	dec := yamlv3.NewDecoder(bytes.NewReader(raw))
	for {
		var doc yamlv3.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("parse raw YAML: %v", err)
		}
		checkNodeDuplicateKeys(t, &doc)
	}
}

func checkNodeDuplicateKeys(t *testing.T, n *yamlv3.Node) {
	t.Helper()
	if n.Kind == yamlv3.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if seen[k] {
				t.Fatalf("duplicate YAML key %q at line %d", k, n.Content[i].Line)
			}
			seen[k] = true
			checkNodeDuplicateKeys(t, n.Content[i+1])
		}
		return
	}
	for _, child := range n.Content {
		checkNodeDuplicateKeys(t, child)
	}
}
