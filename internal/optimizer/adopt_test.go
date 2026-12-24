package optimizer

import (
	"errors"
	"reflect"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func makeTestRes(apiVersion, kind, ns, name string, extra map[string]any) *unstructured.Unstructured {
	obj := map[string]any{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata": map[string]any{
			"name":      name,
			"namespace": ns,
		},
	}
	for k, v := range extra {
		obj[k] = v
	}
	return &unstructured.Unstructured{Object: obj}
}

func TestAdoptBasePass(t *testing.T) {
	t.Parallel()

	t.Run("whole base fast path returns empty overlay without RenderResources or Candidates", func(t *testing.T) {
		t.Parallel()
		dep := makeTestRes("apps/v1", "Deployment", "default", "prototype-web", map[string]any{"replicas": int64(2)})
		key := manifest.KeyOf(dep)

		renderResourcesCalled := false
		candidatesCalled := false
		ctx := Context{
			Base:    map[string]any{"res": "web"},
			Targets: map[manifest.ResourceKey]*unstructured.Unstructured{key: dep},
			Copy:    deepCopyMap,
			Merge:   testMerge,
			RenderResources: func(map[string]any) ([]*unstructured.Unstructured, error) {
				renderResourcesCalled = true
				return nil, nil
			},
			Verify: func(values map[string]any) bool {
				return reflect.DeepEqual(values, map[string]any{"res": "web"})
			},
		}

		initial := State{
			Overlay: map[string]any{
				"disabled":    true,
				"extraDeploy": map[string]any{"dep": dep.Object},
			},
			ExtraDeploy: map[manifest.ResourceKey]string{key: "dep"},
		}
		got, err := Run(ctx, initial, AdoptBasePass{
			Candidates: func(AdoptRequest) ([]AdoptCandidate, error) {
				candidatesCalled = true
				return nil, nil
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if renderResourcesCalled || candidatesCalled {
			t.Fatalf("fast path must not call RenderResources (%v) or Candidates (%v)", renderResourcesCalled, candidatesCalled)
		}
		if len(got.Overlay) != 0 || len(got.ExtraDeploy) != 0 {
			t.Fatalf("expected empty overlay and ExtraDeploy, got overlay=%#v extra=%#v", got.Overlay, got.ExtraDeploy)
		}
	})

	t.Run("commits first verified candidate per matching resource and records section, subchart, and top adoptions", func(t *testing.T) {
		t.Parallel()

		resA := makeTestRes("v1", "ConfigMap", "default", "a", nil)
		resB := makeTestRes("apps/v1", "Deployment", "default", "b", nil)
		resC := makeTestRes("example.io/v1", "Route", "default", "c", nil)
		resUnmatched := makeTestRes("v1", "Service", "default", "d", nil)

		targets := map[manifest.ResourceKey]*unstructured.Unstructured{
			manifest.KeyOf(resA):         resA,
			manifest.KeyOf(resB):         resB,
			manifest.KeyOf(resC):         resC,
			manifest.KeyOf(resUnmatched): resUnmatched,
		}

		ctx := Context{
			Base:    map[string]any{"base": true},
			Targets: targets,
			Copy:    deepCopyMap,
			Merge:   testMerge,
			RenderResources: func(map[string]any) ([]*unstructured.Unstructured, error) {
				return []*unstructured.Unstructured{resA, resB, resC}, nil
			},
			Verify: func(values map[string]any) bool {
				return values["valid"] == true
			},
		}

		initial := State{
			Overlay: map[string]any{"valid": true},
			ExtraDeploy: map[manifest.ResourceKey]string{
				manifest.KeyOf(resA):         "a",
				manifest.KeyOf(resB):         "b",
				manifest.KeyOf(resC):         "c",
				manifest.KeyOf(resUnmatched): "d",
			},
		}

		pass := AdoptBasePass{
			Candidates: func(req AdoptRequest) ([]AdoptCandidate, error) {
				switch req.TargetKey.Name {
				case "a":
					return []AdoptCandidate{
						{Overlay: map[string]any{"valid": false}, TopSection: "wrong"},
						{Overlay: map[string]any{"valid": true, "step": "a"}, TopSection: "topA"},
					}, nil
				case "b":
					return []AdoptCandidate{
						{Overlay: map[string]any{"valid": true, "step": "b"}, Section: "secB", Key: "keyB"},
					}, nil
				case "c":
					return []AdoptCandidate{
						{Overlay: map[string]any{"valid": true, "step": "c"}, Subchart: "subC", Collection: "colC", Key: "keyC"},
					}, nil
				default:
					return nil, errors.New("unexpected candidate request for unmatched resource")
				}
			},
		}

		got, err := Run(ctx, initial, pass)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 1 || got.ExtraDeploy[manifest.KeyOf(resUnmatched)] != "d" {
			t.Fatalf("expected only unmatched resource remaining, got %#v", got.ExtraDeploy)
		}
		if !got.AdoptedTopSections["topA"] || !got.AdoptedKeys["secB"]["keyB"] || !got.AdoptedSubchartKeys["subC"]["colC"]["keyC"] {
			t.Fatalf("unexpected adoption records: keys=%#v sub=%#v top=%#v", got.AdoptedKeys, got.AdoptedSubchartKeys, got.AdoptedTopSections)
		}
		// Sorted by APIVersion: apps/v1 (b) < example.io/v1 (c) < v1 (a), so "a" is committed last.
		if got.Overlay["step"] != "a" {
			t.Fatalf("expected last committed candidate overlay (step a), got %#v", got.Overlay)
		}
	})

	t.Run("rolls back when no candidate verifies and propagates candidate generator errors", func(t *testing.T) {
		t.Parallel()

		res := makeTestRes("apps/v1", "StatefulSet", "default", "db", nil)
		key := manifest.KeyOf(res)

		ctx := Context{
			Base:    map[string]any{"base": true},
			Targets: map[manifest.ResourceKey]*unstructured.Unstructured{key: res},
			Copy:    deepCopyMap,
			Merge:   testMerge,
			RenderResources: func(map[string]any) ([]*unstructured.Unstructured, error) {
				return []*unstructured.Unstructured{res}, nil
			},
			Verify: func(values map[string]any) bool {
				return false
			},
		}
		initial := State{
			Overlay:     map[string]any{"keep": "baseline"},
			ExtraDeploy: map[manifest.ResourceKey]string{key: "sts-db"},
		}

		got, err := Run(ctx, initial, AdoptBasePass{
			Candidates: func(AdoptRequest) ([]AdoptCandidate, error) {
				return []AdoptCandidate{
					{Overlay: map[string]any{"keep": "rejected"}, Section: "s", Key: "db"},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 1 || got.Overlay["keep"] != "baseline" {
			t.Fatalf("expected clean rollback, got overlay=%#v extra=%#v", got.Overlay, got.ExtraDeploy)
		}

		if _, err := Run(ctx, initial, AdoptBasePass{
			Candidates: func(AdoptRequest) ([]AdoptCandidate, error) {
				return nil, errors.New("cue boom")
			},
		}); err == nil {
			t.Fatal("expected candidate generator error to propagate")
		}
	})
}
