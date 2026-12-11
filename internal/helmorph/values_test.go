package helmorph

import (
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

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

		got := pruneOverlay(loaded, base, overlay, []*unstructured.Unstructured{target}, testReleaseName, "")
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

		got := pruneOverlay(loaded, base, overlay, []*unstructured.Unstructured{target}, testReleaseName, "")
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

		got := pruneOverlay(loaded, base, overlay, []*unstructured.Unstructured{target}, testReleaseName, "")
		if !reflect.DeepEqual(got, overlay) {
			t.Fatalf("expected unsatisfied fields and disablement to be preserved:\ngot:  %#v\nwant: %#v", got, overlay)
		}
	})
}
