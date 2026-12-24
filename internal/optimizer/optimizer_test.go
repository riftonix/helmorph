package optimizer

import (
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type funcPass struct {
	name string
	fn   func(Context, State) (State, error)
}

func (p funcPass) Name() string { return p.name }

func (p funcPass) Apply(ctx Context, state State) (State, error) {
	return p.fn(ctx, state)
}

func testMerge(layers ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, layer := range layers {
		if layer == nil {
			continue
		}
		mergeInto(out, layer)
	}
	return out
}

func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		if srcMap, ok := v.(map[string]any); ok {
			if dstMap, ok := dst[k].(map[string]any); ok {
				mergeInto(dstMap, srcMap)
				continue
			}
			dst[k] = deepCopyMap(srcMap)
			continue
		}
		dst[k] = deepCopyValue(v)
	}
}

func canonicalRender(v map[string]any) ([]byte, error) {
	return json.Marshal(v)
}

func TestRunSequentialAndErrorHandling(t *testing.T) {
	t.Parallel()

	var order []string
	p1 := funcPass{
		name: "first",
		fn: func(_ Context, s State) (State, error) {
			order = append(order, "first")
			next := deepCopyMap(s.Overlay)
			next["a"] = 1
			return State{Overlay: next}, nil
		},
	}
	p2 := funcPass{
		name: "second",
		fn: func(_ Context, s State) (State, error) {
			order = append(order, "second")
			next := deepCopyMap(s.Overlay)
			next["b"] = 2
			return State{Overlay: next}, nil
		},
	}

	got, err := Run(Context{}, State{Overlay: map[string]any{}}, p1, nil, p2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(order, []string{"first", "second"}) {
		t.Fatalf("unexpected execution order: %v", order)
	}
	want := map[string]any{"a": 1, "b": 2}
	if !reflect.DeepEqual(got.Overlay, want) {
		t.Fatalf("overlay mismatch: got %#v, want %#v", got.Overlay, want)
	}

	failing := funcPass{
		name: "boom",
		fn: func(_ Context, _ State) (State, error) {
			return State{}, errors.New("failed")
		},
	}
	if _, err := Run(Context{}, State{Overlay: map[string]any{}}, p1, failing, p2); err == nil || !strings.Contains(err.Error(), "optimizer pass boom: failed") {
		t.Fatalf("expected wrapped pass error, got %v", err)
	}
}

func TestPrunePassBehavior(t *testing.T) {
	t.Parallel()

	t.Run("returns empty overlay when base alone verifies", func(t *testing.T) {
		t.Parallel()
		ctx := Context{
			Base:   map[string]any{"replicas": 3},
			Copy:   deepCopyMap,
			Merge:  testMerge,
			Render: canonicalRender,
			Verify: func(m map[string]any) bool { return m["replicas"] == 3 },
		}
		got, err := Run(ctx, State{Overlay: map[string]any{"replicas": 3, "extra": "x"}}, PrunePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.Overlay) != 0 {
			t.Fatalf("expected empty overlay, got %#v", got.Overlay)
		}
	})

	t.Run("prunes base-covered and indirectly provided keys while retaining chart defaults and required nulls", func(t *testing.T) {
		t.Parallel()

		// Simulate chart rendering:
		// - image defaults to base.defaultImage if omitted from app
		// - pullPolicy defaults to "IfNotPresent" even if absent from base
		// - extraDeploy entries render unless null
		renderSimulated := func(values map[string]any) ([]byte, error) {
			res := map[string]any{}
			if app, ok := values["app"].(map[string]any); ok {
				img, _ := app["image"].(string)
				if img == "" {
					img, _ = values["defaultImage"].(string)
				}
				pp, _ := app["pullPolicy"].(string)
				if pp == "" {
					pp = "IfNotPresent"
				}
				res["image"] = img
				res["pullPolicy"] = pp
			}
			if extra, ok := values["extraDeploy"].(map[string]any); ok {
				active := map[string]any{}
				for k, v := range extra {
					if v != nil && v != "inactive" {
						active[k] = v
					}
				}
				if len(active) > 0 {
					res["extraDeploy"] = active
				}
			}
			return json.Marshal(res)
		}

		wantRendered := `{"image":"nginx","pullPolicy":"IfNotPresent"}`
		base := map[string]any{
			"defaultImage": "nginx",
			"extraDeploy": map[string]any{
				"active":   "manifest",
				"inactive": "inactive",
			},
		}
		overlay := map[string]any{
			"app": map[string]any{
				"image":      "nginx",        // covered indirectly by base.defaultImage -> prune
				"pullPolicy": "IfNotPresent", // matches chart default, NOT in base -> keep
			},
			"extraDeploy": map[string]any{
				"active":   nil, // required null -> keep
				"inactive": nil, // unnecessary null for inactive base entry -> prune
			},
		}

		ctx := Context{
			Base:   base,
			Copy:   deepCopyMap,
			Merge:  testMerge,
			Render: renderSimulated,
			Verify: func(values map[string]any) bool {
				out, err := renderSimulated(values)
				return err == nil && string(out) == wantRendered
			},
		}

		got, err := Run(ctx, State{Overlay: overlay}, PrunePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{
			"app": map[string]any{
				"pullPolicy": "IfNotPresent",
			},
			"extraDeploy": map[string]any{
				"active": nil,
			},
		}
		if !reflect.DeepEqual(got.Overlay, want) {
			t.Fatalf("pruned overlay mismatch:\ngot:  %#v\nwant: %#v", got.Overlay, want)
		}
		// Ensure input overlay was not mutated.
		if _, exists := overlay["app"].(map[string]any)["image"]; !exists {
			t.Fatalf("input overlay was mutated: %#v", overlay)
		}
	})

	t.Run("rolls back removal when verification fails and keeps empty child map if required", func(t *testing.T) {
		t.Parallel()

		base := map[string]any{
			"defaultImage": "nginx",
		}
		overlay := map[string]any{
			"containers": map[string]any{
				"app": map[string]any{
					"image": "nginx",
				},
			},
		}
		// Require containers.app map to exist (even empty) for verification to succeed.
		ctx := Context{
			Base:   base,
			Copy:   deepCopyMap,
			Merge:  testMerge,
			Render: canonicalRender,
			Verify: func(values map[string]any) bool {
				c, ok := values["containers"].(map[string]any)
				if !ok {
					return false
				}
				_, hasApp := c["app"].(map[string]any)
				return hasApp && values["defaultImage"] == "nginx"
			},
		}

		got, err := Run(ctx, State{Overlay: overlay}, PrunePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{
			"containers": map[string]any{
				"app": map[string]any{},
			},
		}
		if !reflect.DeepEqual(got.Overlay, want) {
			t.Fatalf("pruned overlay mismatch:\ngot:  %#v\nwant: %#v", got.Overlay, want)
		}
	})
}

func TestOptimizerHasNoForbiddenDependencies(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"helm.sh/helm", "cuelang.org/go", "internal/mapping"}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", entry.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, imp := range file.Imports {
			for _, bad := range forbidden {
				if strings.Contains(imp.Path.Value, bad) {
					t.Errorf("%s must not import %s (%s)", entry.Name(), bad, imp.Path.Value)
				}
			}
		}
	}
}
