package optimizer

import (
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

	t.Run("whole base fast path returns empty overlay without RenderResources", func(t *testing.T) {
		t.Parallel()
		dep := makeTestRes("apps/v1", "Deployment", "default", "prototype-web", map[string]any{"replicas": int64(2)})
		key := manifest.KeyOf(dep)

		renderResourcesCalled := false
		ctx := Context{
			Base:    map[string]any{"deployments": map[string]any{"web": map[string]any{"replicas": int64(2)}}},
			Targets: map[manifest.ResourceKey]*unstructured.Unstructured{key: dep},
			Copy:    deepCopyMap,
			Merge:   testMerge,
			RenderResources: func(map[string]any) ([]*unstructured.Unstructured, error) {
				renderResourcesCalled = true
				return nil, nil
			},
			Verify: func(values map[string]any) bool {
				return reflect.DeepEqual(values, map[string]any{"deployments": map[string]any{"web": map[string]any{"replicas": int64(2)}}})
			},
		}

		initial := State{
			Overlay: map[string]any{
				"deployments": map[string]any{"web": map[string]any{"disabled": true}},
				"extraDeploy": map[string]any{"deployment-prototype-web": dep.Object},
			},
			ExtraDeploy: map[manifest.ResourceKey]string{key: "deployment-prototype-web"},
		}
		got, err := Run(ctx, initial, AdoptBasePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if renderResourcesCalled {
			t.Fatal("fast path must not call RenderResources")
		}
		if len(got.Overlay) != 0 || len(got.ExtraDeploy) != 0 {
			t.Fatalf("expected empty overlay and ExtraDeploy, got overlay=%#v extra=%#v", got.Overlay, got.ExtraDeploy)
		}
	})

	t.Run("partial adoption adopts matching Deployment, extraDeploy CRD, and envs while leaving unmatched Service", func(t *testing.T) {
		t.Parallel()

		depWeb := makeTestRes("apps/v1", "Deployment", "default", "prototype-web", map[string]any{"replicas": int64(2)})
		depOld := makeTestRes("apps/v1", "Deployment", "default", "prototype-old", map[string]any{"replicas": int64(1)})
		crd := makeTestRes("monitoring.coreos.com/v1", "PodMonitor", "default", "prototype-web", nil)
		envCM := makeTestRes("v1", "ConfigMap", "default", "prototype-envs", map[string]any{"data": map[string]any{"A": "1"}})
		svcNew := makeTestRes("v1", "Service", "default", "prototype-web", nil)

		targets := []*unstructured.Unstructured{depWeb, crd, envCM, svcNew}
		targetMap := map[manifest.ResourceKey]*unstructured.Unstructured{}
		for _, r := range targets {
			targetMap[manifest.KeyOf(r)] = r
		}

		renderSimulated := func(values map[string]any) ([]*unstructured.Unstructured, error) {
			var out []*unstructured.Unstructured
			if deps, ok := values["deployments"].(map[string]any); ok {
				if e, ok := deps["web"].(map[string]any); ok && !isDisabledEntry(e) {
					out = append(out, depWeb)
				}
				if e, ok := deps["old"].(map[string]any); ok && !isDisabledEntry(e) {
					out = append(out, depOld)
				}
			}
			if envs, exists := values["envs"]; exists && envs != nil {
				out = append(out, envCM)
			}
			if extra, ok := values["extraDeploy"].(map[string]any); ok {
				for _, v := range extra {
					if v == nil {
						continue
					}
					if m, ok := v.(map[string]any); ok {
						out = append(out, &unstructured.Unstructured{Object: m})
					} else if s, ok := v.(string); ok && s == "base-crd" {
						out = append(out, crd)
					}
				}
			}
			return out, nil
		}

		base := map[string]any{
			"deployments": map[string]any{
				"web": map[string]any{"replicas": int64(2)},
				"old": map[string]any{"replicas": int64(1)},
			},
			"envs": map[string]any{"A": "1"},
			"extraDeploy": map[string]any{
				"base-pm": "base-crd",
			},
		}

		initial := State{
			Overlay: map[string]any{
				"deployments": map[string]any{
					"web": map[string]any{"disabled": true},
					"old": map[string]any{"disabled": true},
				},
				"envs": nil,
				"extraDeploy": map[string]any{
					"base-pm":                  nil,
					"deployment-prototype-web": depWeb.Object,
					"podmonitor-prototype-web": crd.Object,
					"configmap-prototype-envs": envCM.Object,
					"service-prototype-web":    svcNew.Object,
				},
			},
			ExtraDeploy: map[manifest.ResourceKey]string{
				manifest.KeyOf(depWeb): "deployment-prototype-web",
				manifest.KeyOf(crd):    "podmonitor-prototype-web",
				manifest.KeyOf(envCM):  "configmap-prototype-envs",
				manifest.KeyOf(svcNew): "service-prototype-web",
			},
		}

		ctx := Context{
			Base:            base,
			Targets:         targetMap,
			Copy:            deepCopyMap,
			Merge:           testMerge,
			RenderResources: renderSimulated,
			Verify: func(values map[string]any) bool {
				rendered, err := renderSimulated(values)
				if err != nil {
					return false
				}
				return manifest.VerifySet(targets, rendered, "default").OK()
			},
		}

		got, err := Run(ctx, initial, AdoptBasePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(got.ExtraDeploy) != 1 || got.ExtraDeploy[manifest.KeyOf(svcNew)] != "service-prototype-web" {
			t.Fatalf("expected only svcNew remaining in ExtraDeploy, got %#v", got.ExtraDeploy)
		}
		if !got.AdoptedKeys["deployments"]["web"] || !got.AdoptedKeys["extraDeploy"]["base-pm"] || !got.AdoptedTopSections["envs"] {
			t.Fatalf("unexpected adoption records: keys=%#v top=%#v", got.AdoptedKeys, got.AdoptedTopSections)
		}
		wantOverlay := map[string]any{
			"deployments": map[string]any{
				"old": map[string]any{"disabled": true},
			},
			"extraDeploy": map[string]any{
				"service-prototype-web": svcNew.Object,
			},
		}
		if !reflect.DeepEqual(got.Overlay, wantOverlay) {
			t.Fatalf("overlay mismatch:\ngot:  %#v\nwant: %#v", got.Overlay, wantOverlay)
		}
	})

	t.Run("subchart adoption expands enabled false into per-entry nulls for extraneous routes", func(t *testing.T) {
		t.Parallel()

		routeA := makeTestRes("gateway.networking.k8s.io/v1", "HTTPRoute", "prod", "route-a", nil)
		routeB := makeTestRes("gateway.networking.k8s.io/v1", "HTTPRoute", "prod", "route-b", nil)
		targets := []*unstructured.Unstructured{routeA}

		renderSimulated := func(values map[string]any) ([]*unstructured.Unstructured, error) {
			var out []*unstructured.Unstructured
			if gw, ok := values["nuc-native-gateway"].(map[string]any); ok {
				if enabled, ok := gw["enabled"].(bool); ok && enabled {
					if routes, ok := gw["httpRoutes"].(map[string]any); ok {
						if routes["route-a"] != nil {
							out = append(out, routeA)
						}
						if routes["route-b"] != nil {
							out = append(out, routeB)
						}
					}
				}
			}
			if extra, ok := values["extraDeploy"].(map[string]any); ok {
				for _, v := range extra {
					if m, ok := v.(map[string]any); ok {
						out = append(out, &unstructured.Unstructured{Object: m})
					}
				}
			}
			return out, nil
		}

		base := map[string]any{
			"nuc-native-gateway": map[string]any{
				"enabled": true,
				"httpRoutes": map[string]any{
					"__helm_docs_example__": map[string]any{},
					"route-a":               map[string]any{},
					"route-b":               map[string]any{},
				},
			},
		}
		initial := State{
			Overlay: map[string]any{
				"nuc-native-gateway": map[string]any{"enabled": false},
				"extraDeploy":        map[string]any{"httproute-route-a": routeA.Object},
			},
			ExtraDeploy: map[manifest.ResourceKey]string{
				manifest.KeyOf(routeA): "httproute-route-a",
			},
		}

		ctx := Context{
			Base:            base,
			Targets:         map[manifest.ResourceKey]*unstructured.Unstructured{manifest.KeyOf(routeA): routeA},
			Copy:            deepCopyMap,
			Merge:           testMerge,
			RenderResources: renderSimulated,
			Verify: func(values map[string]any) bool {
				rendered, err := renderSimulated(values)
				if err != nil {
					return false
				}
				return manifest.VerifySet(targets, rendered, "prod").OK()
			},
		}

		got, err := Run(ctx, initial, AdoptBasePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 0 {
			t.Fatalf("expected all targets adopted, remaining: %#v", got.ExtraDeploy)
		}
		if !got.AdoptedSubchartKeys["nuc-native-gateway"]["httpRoutes"]["route-a"] {
			t.Fatalf("expected adopted subchart key recorded: %#v", got.AdoptedSubchartKeys)
		}
		wantOverlay := map[string]any{
			"nuc-native-gateway": map[string]any{
				"httpRoutes": map[string]any{
					"route-b": nil,
				},
			},
		}
		if !reflect.DeepEqual(got.Overlay, wantOverlay) {
			t.Fatalf("overlay mismatch:\ngot:  %#v\nwant: %#v", got.Overlay, wantOverlay)
		}
	})

	t.Run("rolls back adoption when un-disabling produces extra unwanted resource", func(t *testing.T) {
		t.Parallel()

		sts := makeTestRes("apps/v1", "StatefulSet", "default", "prototype-db", nil)
		headless := makeTestRes("v1", "Service", "default", "prototype-db", nil)
		targets := []*unstructured.Unstructured{sts}

		renderSimulated := func(values map[string]any) ([]*unstructured.Unstructured, error) {
			var out []*unstructured.Unstructured
			if m, ok := values["statefulSets"].(map[string]any); ok {
				if e, ok := m["db"].(map[string]any); ok && !isDisabledEntry(e) {
					// Enabling base StatefulSet also synthesizes an unwanted headless Service.
					out = append(out, sts, headless)
				}
			}
			if extra, ok := values["extraDeploy"].(map[string]any); ok {
				for _, v := range extra {
					if m, ok := v.(map[string]any); ok {
						out = append(out, &unstructured.Unstructured{Object: m})
					}
				}
			}
			return out, nil
		}

		base := map[string]any{
			"statefulSets": map[string]any{"db": map[string]any{"replicas": int64(1)}},
		}
		initial := State{
			Overlay: map[string]any{
				"statefulSets": map[string]any{"db": map[string]any{"disabled": true}},
				"extraDeploy":  map[string]any{"statefulset-prototype-db": sts.Object},
			},
			ExtraDeploy: map[manifest.ResourceKey]string{
				manifest.KeyOf(sts): "statefulset-prototype-db",
			},
		}
		ctx := Context{
			Base:            base,
			Targets:         map[manifest.ResourceKey]*unstructured.Unstructured{manifest.KeyOf(sts): sts},
			Copy:            deepCopyMap,
			Merge:           testMerge,
			RenderResources: renderSimulated,
			Verify: func(values map[string]any) bool {
				rendered, err := renderSimulated(values)
				if err != nil {
					return false
				}
				return manifest.VerifySet(targets, rendered, "default").OK()
			},
		}

		got, err := Run(ctx, initial, AdoptBasePass{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 1 || !reflect.DeepEqual(got.Overlay, initial.Overlay) {
			t.Fatalf("expected failed adoption to roll back cleanly, got overlay=%#v extra=%#v", got.Overlay, got.ExtraDeploy)
		}
	})
}
