package mapping

import (
	"reflect"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func testWorkload(apiVersion, kind, name string, podSpec map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": name},
		"spec":       map[string]any{"template": map[string]any{"spec": podSpec}},
	}}
}

func runSingleReconcile(
	section, entryKey string,
	target, rendered *unstructured.Unstructured,
	overlay, base map[string]any,
	adoptedKeys map[string]map[string]bool,
) (map[string]any, bool) {
	key := manifest.KeyOf(target)
	return ReconcileRenderedWorkloads(
		overlay,
		base,
		[]ResourceDecision{{Key: key, Section: section, EntryKey: entryKey}},
		map[manifest.ResourceKey]*unstructured.Unstructured{key: target},
		[]*unstructured.Unstructured{rendered},
		adoptedKeys,
	)
}

func TestReconcileRenderedWorkloads(t *testing.T) {
	t.Parallel()

	t.Run("removes duplicates across all additive fields with numeric canonicalization", func(t *testing.T) {
		t.Parallel()

		volNorm := map[string]any{"name": "cfg", "configMap": map[string]any{"name": "shared", "defaultMode": int64(420)}}
		volOv := map[string]any{"name": "cfg", "configMap": map[string]any{"name": "shared", "defaultMode": int(420)}}
		sec := map[string]any{"name": "regcred"}
		sharedEnv := map[string]any{"name": "SHARED", "value": "1"}
		localEnv := map[string]any{"name": "LOCAL", "value": "2"}
		ef := map[string]any{"configMapRef": map[string]any{"name": "shared-cm", "optional": true}}
		vm := map[string]any{"name": "cfg", "mountPath": "/etc/cfg", "readOnly": true}

		target := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes": []any{volNorm}, "imagePullSecrets": []any{sec},
			"initContainers": []any{map[string]any{"name": "init", "volumeMounts": []any{vm}}},
			"containers":     []any{map[string]any{"name": "app", "env": []any{sharedEnv, localEnv}, "envFrom": []any{ef}, "volumeMounts": []any{vm}}},
		})
		rendered := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes": []any{volNorm, volNorm}, "imagePullSecrets": []any{sec, sec},
			"initContainers": []any{map[string]any{"name": "init", "volumeMounts": []any{vm, vm}}},
			"containers":     []any{map[string]any{"name": "app", "env": []any{sharedEnv, sharedEnv, localEnv}, "envFrom": []any{ef, ef}, "volumeMounts": []any{vm, vm}}},
		})
		overlay := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"extraVolumes": []any{volOv}, "extraImagePullSecrets": []any{sec},
			"initContainers": map[string]any{"init": map[string]any{"volumeMounts": []any{vm}}},
			"containers":     map[string]any{"app": map[string]any{"env": []any{sharedEnv, localEnv}, "envFrom": []any{ef}, "volumeMounts": []any{vm}}},
		}}}

		got, changed := runSingleReconcile("deployments", "web", target, rendered, overlay, map[string]any{}, nil)
		if !changed {
			t.Fatal("expected overlay to change")
		}
		if _, ok := overlay["deployments"].(map[string]any)["web"].(map[string]any)["extraVolumes"]; !ok {
			t.Fatal("input overlay must not be mutated")
		}
		web := got["deployments"].(map[string]any)["web"].(map[string]any)
		for _, k := range []string{"extraVolumes", "extraImagePullSecrets"} {
			if _, ok := web[k]; ok {
				t.Fatalf("expected %s deleted, got %#v", k, web[k])
			}
		}
		if _, ok := web["initContainers"].(map[string]any)["init"].(map[string]any)["volumeMounts"]; ok {
			t.Fatal("expected init container volumeMounts deleted")
		}
		appC := web["containers"].(map[string]any)["app"].(map[string]any)
		if !reflect.DeepEqual(appC["env"], []any{localEnv}) {
			t.Fatalf("expected only local env kept, got %#v", appC["env"])
		}
		for _, k := range []string{"envFrom", "volumeMounts"} {
			if _, ok := appC[k]; ok {
				t.Fatalf("expected app container %s deleted, got %#v", k, appC[k])
			}
		}
	})

	t.Run("preserves intentional repetitions using NXS prepend vs append order", func(t *testing.T) {
		t.Parallel()

		envA, envB := map[string]any{"name": "A", "value": "1"}, map[string]any{"name": "B", "value": "2"}
		volA, volB := map[string]any{"name": "a", "emptyDir": map[string]any{}}, map[string]any{"name": "b", "emptyDir": map[string]any{}}
		secA, secB := map[string]any{"name": "sec-a"}, map[string]any{"name": "sec-b"}
		vmA, vmB := map[string]any{"name": "a", "mountPath": "/a"}, map[string]any{"name": "b", "mountPath": "/b"}

		target := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes": []any{volA, volB, volA}, "imagePullSecrets": []any{secA, secB, secA},
			"containers": []any{map[string]any{"name": "app", "env": []any{envA, envB, envA}, "volumeMounts": []any{vmA, vmB, vmA}}},
		})
		rendered := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes": []any{volA, volB, volA, volA}, "imagePullSecrets": []any{secA, secB, secA, secA},
			"containers": []any{map[string]any{"name": "app", "env": []any{envA, envA, envB, envA}, "volumeMounts": []any{vmA, vmB, vmA, vmA}}},
		})
		overlay := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"extraVolumes": []any{volA, volB, volA}, "extraImagePullSecrets": []any{secA, secB, secA},
			"containers": map[string]any{"app": map[string]any{"env": []any{envA, envB, envA}, "volumeMounts": []any{vmA, vmB, vmA}}},
		}}}

		got, changed := runSingleReconcile("deployments", "web", target, rendered, overlay, map[string]any{}, nil)
		if !changed {
			t.Fatal("expected overlay to change")
		}
		web := got["deployments"].(map[string]any)["web"].(map[string]any)
		appC := web["containers"].(map[string]any)["app"].(map[string]any)
		if !reflect.DeepEqual(web["extraVolumes"], []any{volA, volB}) ||
			!reflect.DeepEqual(web["extraImagePullSecrets"], []any{secA, secB}) ||
			!reflect.DeepEqual(appC["volumeMounts"], []any{vmA, vmB}) ||
			!reflect.DeepEqual(appC["env"], []any{envB, envA}) {
			t.Fatalf("unexpected reconciled order: web=%#v", web)
		}
	})

	t.Run("list-form containers delete empty fields without emitting dead empty slices", func(t *testing.T) {
		t.Parallel()

		vm := map[string]any{"name": "cfg", "mountPath": "/etc/cfg"}
		target := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"containers": []any{map[string]any{"name": "zebra", "volumeMounts": []any{vm}}, map[string]any{"name": "alpha"}},
		})
		rendered := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"containers": []any{map[string]any{"name": "zebra", "volumeMounts": []any{vm, vm}}, map[string]any{"name": "alpha"}},
		})
		overlay := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"containers": []any{map[string]any{"name": "zebra", "volumeMounts": []any{vm}}, map[string]any{"name": "alpha"}},
		}}}
		base := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"containers": []any{map[string]any{"name": "zebra", "volumeMounts": []any{vm}}},
		}}}

		got, changed := runSingleReconcile("deployments", "web", target, rendered, overlay, base, nil)
		if !changed {
			t.Fatal("expected overlay to change")
		}
		zebra := got["deployments"].(map[string]any)["web"].(map[string]any)["containers"].([]any)[0].(map[string]any)
		if _, exists := zebra["volumeMounts"]; exists {
			t.Fatalf("expected volumeMounts deleted inside list-form container, got %#v", zebra["volumeMounts"])
		}
	})

	t.Run("emits empty slice overrides across baseLocalFields for map-form containers and omitted local lists", func(t *testing.T) {
		t.Parallel()

		sharedVol := map[string]any{"name": "shared", "emptyDir": map[string]any{}}
		oldVol := map[string]any{"name": "old", "emptyDir": map[string]any{}}
		oldVM := map[string]any{"name": "old", "mountPath": "/old"}
		sharedEnv := map[string]any{"name": "SHARED", "value": "1"}

		target := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes":    []any{sharedVol},
			"containers": []any{map[string]any{"name": "app", "env": []any{sharedEnv}}},
		})
		rendered := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes":    []any{oldVol, sharedVol, sharedVol},
			"containers": []any{map[string]any{"name": "app", "env": []any{sharedEnv, sharedEnv}, "volumeMounts": []any{oldVM}}},
		})
		overlay := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"extraVolumes": []any{sharedVol},
			"containers":   map[string]any{"app": map[string]any{"env": []any{sharedEnv}}},
		}}}
		base := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"extraVolumes": []any{sharedVol},
			"volumes":      []any{map[string]any{"name": "old", "type": "emptyDir"}},
			"containers":   map[string]any{"app": map[string]any{"env": []any{sharedEnv}, "extraVolumeMounts": []any{oldVM}}},
		}}}

		got, changed := runSingleReconcile("deployments", "web", target, rendered, overlay, base, nil)
		if !changed {
			t.Fatal("expected overlay to change")
		}
		web := got["deployments"].(map[string]any)["web"].(map[string]any)
		appC := web["containers"].(map[string]any)["app"].(map[string]any)
		if !reflect.DeepEqual(web["extraVolumes"], []any{}) ||
			!reflect.DeepEqual(web["volumes"], []any{}) ||
			!reflect.DeepEqual(appC["env"], []any{}) ||
			!reflect.DeepEqual(appC["extraVolumeMounts"], []any{}) {
			t.Fatalf("expected [] overrides across baseLocalFields, got web=%#v", web)
		}
	})

	t.Run("clears sectionGeneral on unexplained excess and respects adoptedKeys guard", func(t *testing.T) {
		t.Parallel()

		ef := map[string]any{"configMapRef": map[string]any{"name": "shared-cm"}}
		target := testWorkload("batch/v1", "Job", "migrate", map[string]any{"containers": []any{map[string]any{"name": "liquibase"}}})
		rendered := testWorkload("batch/v1", "Job", "migrate", map[string]any{"containers": []any{map[string]any{"name": "liquibase", "envFrom": []any{ef}}}})
		overlay := map[string]any{"hooks": map[string]any{"migrate": map[string]any{"containers": map[string]any{"liquibase": map[string]any{"image": "liquibase"}}}}}
		base := map[string]any{"hooksGeneral": map[string]any{"envFrom": []any{ef}}}

		got, changed := runSingleReconcile("hooks", "migrate", target, rendered, overlay, base, nil)
		if !changed || !reflect.DeepEqual(got["hooksGeneral"], map[string]any{"envFrom": []any{}}) {
			t.Fatalf("expected hooksGeneral.envFrom=[], got changed=%v overlay=%#v", changed, got)
		}
		if gotAdopted, changedAdopted := runSingleReconcile("hooks", "migrate", target, rendered, overlay, base, map[string]map[string]bool{"hooks": {"existing": true}}); changedAdopted {
			t.Fatalf("expected hooksGeneral clear skipped with adopted keys, got %#v", gotAdopted)
		}
	})

	t.Run("clears sectionGeneral list when only generic matched and preserves it on general overlap", func(t *testing.T) {
		t.Parallel()

		kerbVol := map[string]any{"name": "kerberos", "emptyDir": map[string]any{}}
		logsVol := map[string]any{"name": "shared-logs", "emptyDir": map[string]any{}}
		kerbVM := map[string]any{"name": "kerberos", "mountPath": "/etc/kerberos"}
		logsVM := map[string]any{"name": "shared-logs", "mountPath": "/var/log/shared"}

		target := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes":    []any{kerbVol},
			"containers": []any{map[string]any{"name": "app", "volumeMounts": []any{kerbVM}}},
		})
		rendered := testWorkload("apps/v1", "Deployment", "web", map[string]any{
			"volumes":    []any{kerbVol, logsVol, kerbVol},
			"containers": []any{map[string]any{"name": "app", "volumeMounts": []any{kerbVM, logsVM, kerbVM}}},
		})
		overlay := map[string]any{"deployments": map[string]any{"web": map[string]any{
			"extraVolumes": []any{kerbVol},
			"containers":   map[string]any{"app": map[string]any{"volumeMounts": []any{kerbVM}}},
		}}}
		base := map[string]any{
			"generic":            map[string]any{"extraVolumes": []any{kerbVol}, "volumeMounts": []any{kerbVM}},
			"deploymentsGeneral": map[string]any{"extraVolumes": []any{logsVol}, "extraVolumeMounts": []any{logsVM}},
		}

		got, changed := runSingleReconcile("deployments", "web", target, rendered, overlay, base, nil)
		if !changed || !reflect.DeepEqual(got["deploymentsGeneral"], map[string]any{"extraVolumes": []any{}, "extraVolumeMounts": []any{}}) {
			t.Fatalf("expected deploymentsGeneral lists cleared, got changed=%v overlay=%#v", changed, got)
		}

		baseOverlap := map[string]any{
			"generic":            map[string]any{"extraVolumes": []any{logsVol}},
			"deploymentsGeneral": map[string]any{"extraVolumes": []any{kerbVol}},
		}
		if gotOverlap, _ := runSingleReconcile("deployments", "web", target, rendered, overlay, baseOverlap, nil); gotOverlap["deploymentsGeneral"] != nil {
			t.Fatalf("expected deploymentsGeneral preserved when its item matched, got %#v", gotOverlap["deploymentsGeneral"])
		}
	})
}
