package helmorph

import (
	"reflect"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/mapping"
	"github.com/riftonix/helmorph/internal/optimizer"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func nestedKeyExists(m map[string]any, path []string) bool {
	if len(path) == 0 {
		return false
	}
	cur := m
	for i, part := range path {
		val, exists := cur[part]
		if !exists {
			return false
		}
		if i == len(path)-1 {
			return true
		}
		next, ok := val.(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	return false
}

func TestParseValuesYAML(t *testing.T) {
	t.Parallel()

	t.Run("empty document returns empty map", func(t *testing.T) {
		t.Parallel()
		got, err := parseValuesYAML([]byte(""))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("expected empty non-nil map, got %#v", got)
		}
	})

	t.Run("null and comments document returns empty map", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{"# comment only\n", "null\n", "~\n"} {
			got, err := parseValuesYAML([]byte(input))
			if err != nil {
				t.Fatalf("input %q: unexpected error: %v", input, err)
			}
			if got == nil || len(got) != 0 {
				t.Fatalf("input %q: expected empty non-nil map, got %#v", input, got)
			}
		}
	})

	t.Run("valid mapping preserves explicit null", func(t *testing.T) {
		t.Parallel()
		got, err := parseValuesYAML([]byte("a: 1\nb: null\nnested:\n  c: ok\n"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if val, exists := got["b"]; !exists || val != nil {
			t.Fatalf("expected explicit nil for key b, exists=%v val=%#v", exists, val)
		}
	})

	t.Run("rejects non-mapping top-level YAML", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{"- item1\n- item2\n", "\"scalar\"\n", "123\n"} {
			if _, err := parseValuesYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "mapping") {
				t.Fatalf("input %q: expected mapping error, got %v", input, err)
			}
		}
	})

	t.Run("rejects malformed YAML", func(t *testing.T) {
		t.Parallel()
		if _, err := parseValuesYAML([]byte("a: [unclosed\n")); err == nil {
			t.Fatal("expected parse error for malformed YAML")
		}
	})
}

func TestMergeValueMaps(t *testing.T) {
	t.Parallel()

	t.Run("left-to-right precedence with recursive map merge and scalar/list replacement", func(t *testing.T) {
		t.Parallel()
		base1 := map[string]any{
			"defaultImage":    "nginx",
			"defaultImageTag": "1.26.0",
			"list":            []any{"a", "b"},
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": float64(2),
					"containers": map[string]any{
						"app": map[string]any{"image": "nginx"},
					},
				},
			},
		}
		base2 := map[string]any{
			"defaultImageTag": "1.27.5",
			"list":            []any{"c"},
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": float64(3),
				},
			},
		}
		overlay := map[string]any{
			"deployments": map[string]any{
				"web": map[string]any{
					"containers": map[string]any{
						"app": map[string]any{"imageTag": "1.27.5"},
					},
				},
			},
		}

		got := mergeValueMaps(base1, base2, overlay)
		want := map[string]any{
			"defaultImage":    "nginx",
			"defaultImageTag": "1.27.5",
			"list":            []any{"c"},
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": float64(3),
					"containers": map[string]any{
						"app": map[string]any{
							"image":    "nginx",
							"imageTag": "1.27.5",
						},
					},
				},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("merged mismatch:\ngot:  %#v\nwant: %#v", got, want)
		}
	})

	t.Run("preserves explicit nil and clears previous subtree on later override", func(t *testing.T) {
		t.Parallel()
		layer1 := map[string]any{
			"keepNil": "value",
			"reset": map[string]any{
				"old": "v1",
			},
		}
		layer2 := map[string]any{
			"keepNil": nil,
			"reset":   nil,
		}
		layer3 := map[string]any{
			"reset": map[string]any{
				"new": "v2",
			},
		}

		got := mergeValueMaps(layer1, layer2, layer3)
		if val, exists := got["keepNil"]; !exists || val != nil {
			t.Fatalf("expected keepNil to remain explicit nil, exists=%v val=%#v", exists, val)
		}
		wantReset := map[string]any{"new": "v2"}
		if !reflect.DeepEqual(got["reset"], wantReset) {
			t.Fatalf("expected reset to discard old keys: got %#v, want %#v", got["reset"], wantReset)
		}
	})

	t.Run("does not mutate input maps or slices", func(t *testing.T) {
		t.Parallel()
		layer1 := map[string]any{
			"nested": map[string]any{"a": "1"},
			"items":  []any{"x"},
		}
		layer2 := map[string]any{
			"nested": map[string]any{"b": "2"},
		}

		merged := mergeValueMaps(layer1, layer2)
		merged["nested"].(map[string]any)["a"] = "changed"
		merged["items"].([]any)[0] = "changed"

		if layer1["nested"].(map[string]any)["a"] != "1" {
			t.Fatalf("layer1 nested map was mutated: %#v", layer1)
		}
		if _, leaked := layer1["nested"].(map[string]any)["b"]; leaked {
			t.Fatalf("layer2 key leaked into layer1: %#v", layer1)
		}
		if layer1["items"].([]any)[0] != "x" {
			t.Fatalf("layer1 slice was mutated: %#v", layer1)
		}
	})
}

func TestPruneOverlay(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)
	target := readBaseline(t)

	t.Run("prunes image and imageTag covered by base defaults", func(t *testing.T) {
		t.Parallel()
		base := map[string]any{
			"defaultImage":    "nginx",
			"defaultImageTag": "1.27.5",
		}
		overlay := map[string]any{
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": int64(3),
					"containers": map[string]any{
						"app": map[string]any{
							"image":    "nginx",
							"imageTag": "1.27.5",
						},
					},
				},
			},
		}

		optCtx := newOptimizerContext(loaded, base, []*unstructured.Unstructured{target}, testReleaseName, "")
		res, err := optimizer.Run(optCtx, optimizer.State{Overlay: overlay}, optimizer.PrunePass{})
		if err != nil {
			t.Fatal(err)
		}
		got := res.Overlay
		want := map[string]any{
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": int64(3),
					"containers": map[string]any{
						"app": map[string]any{},
					},
				},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pruned overlay mismatch:\ngot:  %#v\nwant: %#v", got, want)
		}
	})

	t.Run("returns empty map when base already reproduces target", func(t *testing.T) {
		t.Parallel()
		base, err := parseValuesYAML(readTestData(t, "baseline-values.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		overlay := map[string]any{
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": int64(3),
				},
			},
		}

		optCtx := newOptimizerContext(loaded, base, []*unstructured.Unstructured{target}, testReleaseName, "")
		res, err := optimizer.Run(optCtx, optimizer.State{Overlay: overlay}, optimizer.PrunePass{})
		if err != nil {
			t.Fatal(err)
		}
		got := res.Overlay
		if len(got) != 0 {
			t.Fatalf("expected empty overlay, got %#v", got)
		}
	})

	t.Run("keeps unsatisfied fields and preserves required disablements", func(t *testing.T) {
		t.Parallel()
		base := map[string]any{
			"services": map[string]any{
				"api": map[string]any{
					"ports": []any{map[string]any{"port": 80, "targetPort": 8080}},
				},
			},
		}
		overlay := map[string]any{
			"services": map[string]any{
				"api": map[string]any{"disabled": true},
			},
			"deployments": map[string]any{
				"web": map[string]any{
					"replicas": int64(3),
					"containers": map[string]any{
						"app": map[string]any{
							"image":    "nginx",
							"imageTag": "1.27.5",
						},
					},
				},
			},
		}

		optCtx := newOptimizerContext(loaded, base, []*unstructured.Unstructured{target}, testReleaseName, "")
		res, err := optimizer.Run(optCtx, optimizer.State{Overlay: overlay}, optimizer.PrunePass{})
		if err != nil {
			t.Fatal(err)
		}
		got := res.Overlay
		if !reflect.DeepEqual(got, overlay) {
			t.Fatalf("expected unsatisfied fields and disablement to be preserved:\ngot:  %#v\nwant: %#v", got, overlay)
		}
	})
}

func TestBuildExtraDeployBaselineInvariant(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)

	rawManifests := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
  uid: live-uid-123
  annotations:
    alert-expr: "{{ $labels.app }}"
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
        - name: app
          image: nginx:1.27.5
---
apiVersion: monitoring.coreos.com/v1
kind: PodMonitor
metadata:
  name: prototype-web
  namespace: prod
spec:
  podMetricsEndpoints:
    - path: /metrics
      port: http
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cross-ns-cfg
  namespace: istio-system
data:
  key: val
`)
	targets, err := manifest.Decode(rawManifests)
	if err != nil {
		t.Fatalf("decode targets: %v", err)
	}

	t.Run("plain baseline verifies without base values", func(t *testing.T) {
		t.Parallel()

		baseline, err := mapping.BuildExtraDeployBaseline(targets, mapping.BaselineOptions{
			RenderNamespace: "prod",
		})
		if err != nil {
			t.Fatalf("BuildExtraDeployBaseline failed: %v", err)
		}
		report, err := renderAndVerifySet(loaded, baseline.Overlay, targets, testReleaseName, "prod")
		if err != nil {
			t.Fatalf("render baseline failed: %v", err)
		}
		if !report.OK() {
			t.Fatalf("baseline render mismatch: %v", report.Err())
		}
	})

	t.Run("baseline with complex base values verifies and PrunePass removes inactive base extraDeploy null", func(t *testing.T) {
		t.Parallel()

		baseYAML := []byte(`releasePrefix: "-"
paasTracing:
  enabled: false
deployments:
  legacy:
    replicas: 1
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
services:
  legacy:
    ports:
      - port: 80
        targetPort: 8080
envs:
  APP_ENV: prod
extraDeploy:
  active-cm: |
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: active-from-base
      namespace: {{ .Release.Namespace | quote }}
    data:
      k: v
  crpt-paas-tracing: |
    {{- if .Values.paasTracing.enabled }}
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: tracing
      namespace: {{ .Release.Namespace | quote }}
    data:
      OTEL_ENABLED: "true"
    {{- end }}
nuc-native-gateway:
  enabled: true
  httpRoutes:
    base-route:
      spec:
        hostnames:
          - base.example.com
nuc-victoria-metrics:
  enabled: true
  vmServiceScrapes:
    base-scrape:
      name: base-scrape
      spec:
        endpoints:
          - port: http
`)
		mergedBase, err := parseValuesYAML(baseYAML)
		if err != nil {
			t.Fatalf("parse base: %v", err)
		}

		baseline, err := mapping.BuildExtraDeployBaseline(targets, mapping.BaselineOptions{
			RenderNamespace: "prod",
			Base:            mergedBase,
		})
		if err != nil {
			t.Fatalf("BuildExtraDeployBaseline failed: %v", err)
		}

		report, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, baseline.Overlay), targets, testReleaseName, "prod")
		if err != nil {
			t.Fatalf("render baseline with base failed: %v", err)
		}
		if !report.OK() {
			t.Fatalf("baseline with base mismatch: %v", report.Err())
		}

		optCtx := newOptimizerContext(loaded, mergedBase, targets, testReleaseName, "prod")
		pruned, err := optimizer.Run(optCtx, optimizer.State{Overlay: baseline.Overlay}, optimizer.PrunePass{})
		if err != nil {
			t.Fatalf("PrunePass on baseline failed: %v", err)
		}

		extra := pruned.Overlay["extraDeploy"].(map[string]any)
		if _, hasInactive := extra["crpt-paas-tracing"]; hasInactive {
			t.Fatalf("PrunePass must remove unnecessary null for inactive base extraDeploy entry: %#v", extra)
		}
		if val, hasActive := extra["active-cm"]; !hasActive || val != nil {
			t.Fatalf("PrunePass must preserve required null for active base extraDeploy entry: exists=%v val=%#v", hasActive, val)
		}

		prunedReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, pruned.Overlay), targets, testReleaseName, "prod")
		if err != nil {
			t.Fatalf("render pruned baseline failed: %v", err)
		}
		if !prunedReport.OK() {
			t.Fatalf("pruned baseline mismatch: %v", prunedReport.Err())
		}
	})
}
