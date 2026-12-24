package mapping

import (
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func makeDeployment(name string, replicas int64, containerName, image string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]any{
				"name":      name,
				"namespace": "default",
			},
			"spec": map[string]any{
				"replicas": replicas,
				"template": map[string]any{
					"spec": map[string]any{
						"containers": []any{
							map[string]any{
								"name":  containerName,
								"image": image,
							},
						},
					},
				},
			},
		},
	}
}

func TestSelectorNameOverride(t *testing.T) {
	t.Parallel()

	service := func(key, name string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "Service",
			"metadata": map[string]any{"name": key},
			"spec":     map[string]any{"selector": map[string]any{"app.kubernetes.io/name": name}},
		}}
	}
	web := service("web", "payments")
	api := service("api", "payments")
	for _, tc := range []struct {
		name      string
		resources []*unstructured.Unstructured
		base      map[string]any
		want      string
	}{
		{name: "agreement", resources: []*unstructured.Unstructured{web, api}, want: "payments"},
		{name: "single selector", resources: []*unstructured.Unstructured{web}},
		{name: "late conflict", resources: []*unstructured.Unstructured{web, api, service("other", "orders")}},
		{name: "empty name", resources: []*unstructured.Unstructured{web, api, service("empty", "")}},
		{name: "explicit empty name", resources: []*unstructured.Unstructured{web, api}, base: map[string]any{"nameOverride": ""}},
		{name: "explicit fullname", resources: []*unstructured.Unstructured{web, api}, base: map[string]any{"generic": map[string]any{"fullnameOverride": "other"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SelectorNameOverride(tc.resources, MapOptions{ReleaseName: "prototype", Base: tc.base}); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMapDeploymentNaming(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		deployName  string
		releaseName string
		base        map[string]any
		wantKey     string
		wantErr     string
	}{
		{
			name:        "default release prefix without base",
			deployName:  "prototype-web",
			releaseName: "prototype",
			wantKey:     "web",
		},
		{
			name:        "null prefix and suffix in base use defaults",
			deployName:  "prototype-web",
			releaseName: "prototype",
			base: map[string]any{
				"releasePrefix": nil,
				"generic":       map[string]any{"nameSuffix": nil},
			},
			wantKey: "web",
		},
		{
			name:        "unprefixed with releasePrefix dash in base",
			deployName:  "web",
			releaseName: "prototype",
			base:        map[string]any{"releasePrefix": "-"},
			wantKey:     "web",
		},
		{
			name:        "custom releasePrefix in base",
			deployName:  "prod-web",
			releaseName: "prototype",
			base:        map[string]any{"releasePrefix": "prod"},
			wantKey:     "web",
		},
		{
			name:        "nameOverride in base",
			deployName:  "myapp-web",
			releaseName: "prototype",
			base:        map[string]any{"nameOverride": "myapp"},
			wantKey:     "web",
		},
		{
			name:        "generic fullnameOverride and nameSuffix in base",
			deployName:  "custom-v2-web",
			releaseName: "prototype",
			base: map[string]any{
				"nameOverride": "ignored",
				"generic": map[string]any{
					"fullnameOverride": "custom",
					"nameSuffix":       "v2",
				},
			},
			wantKey: "web",
		},
		{
			name:        "releasePrefix takes precedence over nameOverride and generic",
			deployName:  "fixed-web",
			releaseName: "prototype",
			base: map[string]any{
				"releasePrefix": "fixed",
				"nameOverride":  "ignored",
				"generic": map[string]any{
					"fullnameOverride": "also-ignored",
					"nameSuffix":       "v2",
				},
			},
			wantKey: "web",
		},
		{
			name:        "rejects name without effective release prefix",
			deployName:  "web",
			releaseName: "prototype",
			wantErr:     `does not match effective NXS naming prefix "prototype-"`,
		},
		{
			name:        "rejects name equal to prefix with empty resource key",
			deployName:  "prototype-",
			releaseName: "prototype",
			wantErr:     `does not match effective NXS naming prefix "prototype-"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			input := makeDeployment(test.deployName, 3, "app", "registry.example.com:5000/nginx:1.27.5")
			got, err := MapDeployment(input, test.releaseName, test.base)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if _, hasPrefix := got["releasePrefix"]; hasPrefix {
				t.Fatalf("output must not emit releasePrefix: %#v", got)
			}
			want := map[string]any{
				"deployments": map[string]any{
					test.wantKey: map[string]any{
						"replicas": int64(3),
						"containers": map[string]any{
							"app": map[string]any{
								"image":    "registry.example.com:5000/nginx",
								"imageTag": "1.27.5",
							},
						},
					},
				},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("output mismatch:\ngot:  %#v\nwant: %#v", got, want)
			}
		})
	}
}

func TestMapDeploymentDisablementsAndReenable(t *testing.T) {
	t.Parallel()

	base := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{
				"disabled": true,
			},
			"other": map[string]any{
				"replicas": 1,
			},
			"alreadyOff": map[string]any{
				"disabled": true,
			},
			"removed": nil,
		},
		"services": map[string]any{
			"api": map[string]any{
				"ports": []any{map[string]any{"port": 80}},
			},
			"off": map[string]any{
				"disabled": true,
			},
		},
		"jobs": "migrate:\n  containers: []\n",
		"extraDeploy": map[string]any{
			"raw":     "apiVersion: v1\nkind: ConfigMap\n",
			"removed": nil,
		},
		"imagePullSecrets": map[string]any{
			"regcred": "e30=",
		},
		"envs": map[string]any{
			"APP_ENV": "prod",
		},
		"envsString":       "FOO: bar\n",
		"secretEnvs":       map[string]any{},
		"secretEnvsString": "",
	}

	got, err := MapDeployment(makeDeployment("prototype-web", 2, "app", "nginx:1.27.5"), "prototype", base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{
				"disabled": false,
				"replicas": int64(2),
				"containers": map[string]any{
					"app": map[string]any{
						"image":    "nginx",
						"imageTag": "1.27.5",
					},
				},
			},
			"other": map[string]any{
				"disabled": true,
			},
		},
		"services": map[string]any{
			"api": map[string]any{
				"disabled": true,
			},
		},
		"jobs": nil,
		"extraDeploy": map[string]any{
			"raw": nil,
		},
		"imagePullSecrets": map[string]any{
			"regcred": nil,
		},
		"envs":       nil,
		"envsString": nil,
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("disablement output mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}

	// Verify nil keys exist explicitly in the decoded map.
	for _, key := range []string{"jobs", "envs", "envsString"} {
		val, exists := got[key]
		if !exists || val != nil {
			t.Fatalf("expected explicit nil for key %q, exists=%v val=%#v", key, exists, val)
		}
	}
	if _, exists := got["secretEnvs"]; exists {
		t.Fatalf("empty secretEnvs should not be emitted: %#v", got["secretEnvs"])
	}
	if _, exists := got["secretEnvsString"]; exists {
		t.Fatalf("empty secretEnvsString should not be emitted: %#v", got["secretEnvsString"])
	}
}

func TestMapDeploymentRejectsUnsupportedShape(t *testing.T) {
	t.Parallel()

	t.Run("untagged image", func(t *testing.T) {
		t.Parallel()
		if _, err := MapDeployment(makeDeployment("prototype-web", 1, "app", "nginx"), "prototype", nil); err == nil {
			t.Fatal("expected error for untagged image")
		}
	})

	t.Run("digest image", func(t *testing.T) {
		t.Parallel()
		if _, err := MapDeployment(makeDeployment("prototype-web", 1, "app", "nginx@sha256:abc"), "prototype", nil); err == nil {
			t.Fatal("expected error for digest image")
		}
	})

	t.Run("hostNetwork unsupported field", func(t *testing.T) {
		t.Parallel()
		d := makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")
		_ = unstructured.SetNestedField(d.Object, true, "spec", "template", "spec", "hostNetwork")
		if _, err := MapDeployment(d, "prototype", nil); err == nil {
			t.Fatal("expected error for hostNetwork")
		}
	})

	t.Run("selector matchExpressions unsupported", func(t *testing.T) {
		t.Parallel()
		d := makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")
		_ = unstructured.SetNestedSlice(d.Object, []any{map[string]any{"key": "app", "operator": "Exists"}}, "spec", "selector", "matchExpressions")
		if _, err := MapDeployment(d, "prototype", nil); err == nil {
			t.Fatal("expected error for selector.matchExpressions")
		}
	})
}

func TestMapResourcesContainerOrderingAndFullPodSpec(t *testing.T) {
	t.Parallel()

	dep := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "prototype-web",
			"namespace": "prod",
			"labels": map[string]any{
				"helm.sh/chart": "legacy-1.0.0",
				"app":           "web",
			},
			"annotations": map[string]any{"owner": "team-a"},
		},
		"spec": map[string]any{
			"replicas":             int64(2),
			"revisionHistoryLimit": int64(5),
			"strategy":             map[string]any{"type": "Recreate"},
			"selector": map[string]any{
				"matchLabels": map[string]any{"app": "web"},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels":      map[string]any{"app": "web", "tier": "backend"},
					"annotations": map[string]any{"prometheus.io/scrape": "true"},
				},
				"spec": map[string]any{
					"serviceAccountName":            "custom-sa",
					"automountServiceAccountToken":  false,
					"priorityClassName":             "high",
					"dnsPolicy":                     "ClusterFirst",
					"terminationGracePeriodSeconds": int64(45),
					"nodeSelector":                  map[string]any{"disk": "ssd"},
					"tolerations":                   []any{map[string]any{"key": "gpu", "operator": "Exists"}},
					"imagePullSecrets":              []any{map[string]any{"name": "regcred"}},
					"initContainers": []any{
						map[string]any{
							"name":    "init-db",
							"image":   "busybox:1.36",
							"command": []any{"sh", "-c", "echo init"},
						},
					},
					"containers": []any{
						map[string]any{
							"name":            "web",
							"image":           "harbor.example.com/app/web:1.2.3",
							"imagePullPolicy": "Always",
							"ports":           []any{map[string]any{"name": "http", "containerPort": int64(8080)}},
							"env":             []any{map[string]any{"name": "MODE", "value": "prod"}},
							"resources": map[string]any{
								"requests": map[string]any{"cpu": "100m", "memory": "128Mi"},
							},
							"livenessProbe": map[string]any{
								"httpGet": map[string]any{"path": "/health", "port": int64(8080)},
							},
							"volumeMounts": []any{map[string]any{"name": "tmp", "mountPath": "/tmp"}},
						},
						map[string]any{
							"name":  "alpha-sidecar",
							"image": "envoyproxy/envoy:v1.31.0",
						},
					},
					"volumes": []any{map[string]any{"name": "tmp", "emptyDir": map[string]any{}}},
				},
			},
		},
	}}

	res, err := MapResources([]*unstructured.Unstructured{dep}, MapOptions{
		ReleaseName:     "prototype",
		RenderNamespace: "prod",
	})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}

	gen, ok := res.Overlay["generic"].(map[string]any)
	if !ok || gen["useDefaultSelectorLabels"] != false {
		t.Fatalf("expected generic.useDefaultSelectorLabels=false, got %#v", res.Overlay["generic"])
	}
	entry := res.Overlay["deployments"].(map[string]any)["web"].(map[string]any)
	if entry["serviceAccountName"] != "custom-sa" || entry["priorityClassName"] != "high" {
		t.Fatalf("missing pod fields: %#v", entry)
	}
	// Non-alphabetical order ("web", then "alpha-sidecar") must emit a slice preserving order.
	containers, ok := entry["containers"].([]any)
	if !ok || len(containers) != 2 {
		t.Fatalf("expected containers slice preserving order, got %#v", entry["containers"])
	}
	if containers[0].(map[string]any)["name"] != "web" || containers[1].(map[string]any)["name"] != "alpha-sidecar" {
		t.Fatalf("container order not preserved: %#v", containers)
	}
	// Single initContainer is emitted as an idiomatic map.
	inits, ok := entry["initContainers"].(map[string]any)
	if !ok || inits["init-db"] == nil {
		t.Fatalf("expected initContainers map with init-db, got %#v", entry["initContainers"])
	}
}

func TestMapResourcesUnprefixedFallbackAndExtraDeploy(t *testing.T) {
	t.Parallel()

	dep := makeDeployment("web", 2, "app", "nginx:1.27.5")
	podMonitor := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "monitoring.coreos.com/v1",
		"kind":       "PodMonitor",
		"metadata": map[string]any{
			"name":        "web",
			"namespace":   "prod",
			"uid":         "strip-me",
			"annotations": map[string]any{"expr": "{{ $labels.app }}"},
		},
		"spec": map[string]any{"podMetricsEndpoints": []any{map[string]any{"port": "metrics"}}},
	}}
	crossNS := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "monitoring.coreos.com/v1",
		"kind":       "ServiceMonitor",
		"metadata": map[string]any{
			"name":      "web",
			"namespace": "istio-system",
		},
		"spec": map[string]any{"endpoints": []any{map[string]any{"port": "metrics"}}},
	}}
	hostNetDep := makeDeployment("hostnet", 1, "app", "nginx:1.27.5")
	hostNetDep.SetNamespace("prod")
	_ = unstructured.SetNestedField(hostNetDep.Object, true, "spec", "template", "spec", "hostNetwork")

	res, err := MapResources([]*unstructured.Unstructured{dep, podMonitor, crossNS, hostNetDep}, MapOptions{
		ReleaseName:     "prototype",
		RenderNamespace: "prod",
		Base: map[string]any{
			"extraDeploy": map[string]any{
				"inactive-cond": "{{- if .Values.enabled }}...{{- end }}",
			},
		},
	})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}

	if res.Overlay["releasePrefix"] != "-" {
		t.Fatalf("expected automatic releasePrefix fallback '-', got %#v", res.Overlay["releasePrefix"])
	}
	if _, ok := res.Overlay["deployments"].(map[string]any)["web"]; !ok {
		t.Fatalf("expected deployments.web to map natively, got %#v", res.Overlay["deployments"])
	}

	extra := res.Overlay["extraDeploy"].(map[string]any)
	if val, exists := extra["inactive-cond"]; !exists || val != nil {
		t.Fatalf("expected #DisableBase to nullify base extraDeploy entry (pruned later by optimizer): exists=%v val=%#v", exists, val)
	}
	pmObj := extra["podmonitor-web"].(map[string]any)
	pmMeta := pmObj["metadata"].(map[string]any)
	if _, hasNS := pmMeta["namespace"]; hasNS {
		t.Fatalf("release-scoped extraDeploy namespace should be stripped: %#v", pmMeta)
	}
	if _, hasUID := pmMeta["uid"]; hasUID {
		t.Fatalf("runtime uid should be stripped from extraDeploy: %#v", pmMeta)
	}
	gotExpr := pmMeta["annotations"].(map[string]any)["expr"].(string)
	if gotExpr != `{{ "{{" }} $labels.app {{ "}}" }}` {
		t.Fatalf("expected escaped template expression, got %q", gotExpr)
	}

	smObj := extra["servicemonitor-web-istio-system"].(map[string]any)
	if smObj["metadata"].(map[string]any)["namespace"] != "istio-system" {
		t.Fatalf("cross-namespace extraDeploy namespace must be preserved: %#v", smObj["metadata"])
	}
	if _, ok := extra["deployment-hostnet"]; !ok {
		t.Fatalf("expected hostNetwork Deployment to fall back to extraDeploy: %#v", extra)
	}
}

func TestMapResourcesExtraDeployOmitsEmptyMetadataFields(t *testing.T) {
	t.Parallel()

	svcNull := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata": map[string]any{
			"name":        "web",
			"annotations": nil,
			"labels":      nil,
			"finalizers":  nil,
		},
		"spec": map[string]any{
			"internalTrafficPolicy": "Local", // Not supported by the native Service rule.
			"ports":                 []any{map[string]any{"port": int64(80)}},
		},
	}}
	svcEmptyLabels := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata": map[string]any{
			"name":   "api",
			"labels": map[string]any{},
		},
		"spec": map[string]any{
			"internalTrafficPolicy": "Local", // Not supported by the native Service rule.
			"ports":                 []any{map[string]any{"port": int64(80)}},
		},
	}}

	res, err := MapResources([]*unstructured.Unstructured{svcNull, svcEmptyLabels}, MapOptions{ReleaseName: "prototype"})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}
	if len(res.Decisions) != 2 || !res.Decisions[0].IsFallback || !res.Decisions[1].IsFallback {
		t.Fatalf("expected Services to fall back to extraDeploy, got %#v", res.Decisions)
	}
	for _, field := range []string{"annotations", "labels", "finalizers"} {
		_, found, err := unstructured.NestedFieldNoCopy(res.Overlay, "extraDeploy", "service-web", "metadata", field)
		if found || err != nil {
			t.Fatalf("expected fallback to omit null %s, got %#v (err: %v)", field, res.Overlay, err)
		}
	}
	_, found, err := unstructured.NestedFieldNoCopy(res.Overlay, "extraDeploy", "service-api", "metadata", "labels")
	if found || err != nil {
		t.Fatalf("expected fallback to omit empty labels, got %#v (err: %v)", res.Overlay, err)
	}
}

func TestMapResourcesAdditiveBaseSubtractionAndGeneralClear(t *testing.T) {
	t.Parallel()

	dep := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":        "web",
			"annotations": map[string]any{"deployed-by": "ci", "local-ann": "yes"},
		},
		"spec": map[string]any{
			"replicas": int64(2),
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]any{"checksum/paas-tracing": "abc"},
				},
				"spec": map[string]any{
					"containers": []any{
						map[string]any{
							"name":  "app",
							"image": "nginx:1.27.5",
							"env": []any{
								map[string]any{"name": "JMX_PASS", "value": "shared"},
								map[string]any{"name": "APP_ENV", "value": "local"},
							},
							"envFrom": []any{
								map[string]any{"configMapRef": map[string]any{"name": "shared-cm", "optional": true}},
							},
							"volumeMounts": []any{
								map[string]any{"name": "jmx", "mountPath": "/jmx"},
							},
						},
					},
					"volumes": []any{
						map[string]any{"name": "jmx", "emptyDir": map[string]any{}},
					},
				},
			},
		},
	}}

	hookJob := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "Job",
		"metadata": map[string]any{
			"name": "migrate",
			"annotations": map[string]any{
				"helm.sh/hook":               "pre-install,pre-upgrade",
				"helm.sh/hook-weight":        "0",
				"helm.sh/hook-delete-policy": "before-hook-creation,hook-succeeded",
			},
		},
		"spec": map[string]any{
			"template": map[string]any{
				"spec": map[string]any{
					"containers": []any{
						map[string]any{"name": "liquibase", "image": "liquibase:4.0"},
					},
				},
			},
		},
	}}

	sharedEnvFrom := []map[string]any{{"configMapRef": map[string]any{"name": "shared-cm", "optional": true}}}
	res, err := MapResources([]*unstructured.Unstructured{dep, hookJob}, MapOptions{
		ReleaseName: "prototype",
		Base: map[string]any{
			"releasePrefix": "-",
			"hooksGeneral": map[string]any{
				"envFrom": []any{map[string]any{"configMapRef": map[string]any{"name": "shared-cm", "optional": true}}},
			},
		},
		BaseAdditive: map[string]WorkloadAdditive{
			"deployments": {
				Annotations:    map[string]string{"deployed-by": "ci"},
				PodAnnotations: map[string]string{"checksum/paas-tracing": "abc"},
				Env:            []map[string]any{{"name": "JMX_PASS", "value": "shared"}},
				EnvFrom:        sharedEnvFrom,
				Volumes:        []map[string]any{{"name": "jmx", "emptyDir": map[string]any{}}},
				VolumeMounts:   []map[string]any{{"name": "jmx", "mountPath": "/jmx"}},
			},
			"hooks": {
				EnvFrom: sharedEnvFrom,
			},
		},
	})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}

	web := res.Overlay["deployments"].(map[string]any)["web"].(map[string]any)
	if !reflect.DeepEqual(web["annotations"], map[string]any{"local-ann": "yes"}) {
		t.Fatalf("expected base annotations subtracted, got %#v", web["annotations"])
	}
	if _, hasPodAnn := web["podAnnotations"]; hasPodAnn {
		t.Fatalf("expected base podAnnotations subtracted, got %#v", web["podAnnotations"])
	}
	if _, hasVol := web["extraVolumes"]; hasVol {
		t.Fatalf("expected base volumes subtracted, got %#v", web["extraVolumes"])
	}
	appC := web["containers"].(map[string]any)["app"].(map[string]any)
	if !reflect.DeepEqual(appC["env"], []any{map[string]any{"name": "APP_ENV", "value": "local"}}) {
		t.Fatalf("expected only local env kept, got %#v", appC["env"])
	}
	if _, hasEF := appC["envFrom"]; hasEF {
		t.Fatalf("expected base envFrom subtracted, got %#v", appC["envFrom"])
	}
	if _, hasVM := appC["volumeMounts"]; hasVM {
		t.Fatalf("expected base volumeMounts subtracted, got %#v", appC["volumeMounts"])
	}

	hooksGen, ok := res.Overlay["hooksGeneral"].(map[string]any)
	if !ok || !reflect.DeepEqual(hooksGen["envFrom"], []any{}) {
		t.Fatalf("expected hooksGeneral.envFrom=[] override, got %#v", res.Overlay["hooksGeneral"])
	}
}

func TestMapResourcesAllNativeResourceKinds(t *testing.T) {
	t.Parallel()

	resources := []*unstructured.Unstructured{
		{Object: map[string]any{
			"apiVersion": "apps/v1", "kind": "StatefulSet",
			"metadata": map[string]any{"name": "prototype-db"},
			"spec": map[string]any{
				"replicas": int64(1), "serviceName": "prototype-db-headless", "minReadySeconds": int64(5),
				"template":             map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "db", "image": "postgres:16"}}}},
				"volumeClaimTemplates": []any{map[string]any{"metadata": map[string]any{"name": "data"}}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "apps/v1", "kind": "DaemonSet",
			"metadata": map[string]any{"name": "prototype-agent"},
			"spec": map[string]any{
				"updateStrategy": map[string]any{"type": "RollingUpdate"},
				"template":       map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "agent", "image": "fluentbit:3.0"}}}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "Pod",
			"metadata": map[string]any{"name": "prototype-debug"},
			"spec":     map[string]any{"containers": []any{map[string]any{"name": "sh", "image": "alpine:3.20"}}},
		}},
		{Object: map[string]any{
			"apiVersion": "batch/v1", "kind": "Job",
			"metadata": map[string]any{"name": "prototype-seed"},
			"spec": map[string]any{
				"backoffLimit": int64(2),
				"template":     map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "seed", "image": "busybox:1.36"}}}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "batch/v1", "kind": "CronJob",
			"metadata": map[string]any{"name": "prototype-cleanup"},
			"spec": map[string]any{
				"schedule": "0 * * * *", "concurrencyPolicy": "Forbid", "timeZone": "UTC",
				"jobTemplate": map[string]any{
					"metadata": map[string]any{"labels": map[string]any{"job": "cleanup"}},
					"spec":     map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "clean", "image": "busybox:1.36"}}}}},
				},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "Service",
			"metadata": map[string]any{"name": "prototype-api"},
			"spec":     map[string]any{"ports": []any{map[string]any{"name": "http", "port": int64(80), "targetPort": int64(8080)}}},
		}},
		{Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1", "kind": "Ingress",
			"metadata": map[string]any{"name": "prototype-web"},
			"spec": map[string]any{
				"ingressClassName": "nginx",
				"rules": []any{map[string]any{
					"host": "app.example.com",
					"http": map[string]any{"paths": []any{map[string]any{
						"path": "/", "pathType": "Prefix",
						"backend": map[string]any{"service": map[string]any{"name": "prototype-api", "port": map[string]any{"number": int64(80)}}},
					}}},
				}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
			"metadata": map[string]any{"name": "prototype-deny"},
			"spec":     map[string]any{"podSelector": map[string]any{}, "policyTypes": []any{"Ingress"}},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]any{"name": "prototype-cfg"},
			"data":     map[string]any{"APP_MODE": "prod"},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "Secret",
			"metadata": map[string]any{"name": "prototype-creds"},
			"data":     map[string]any{"token": "c2VjcmV0"},
		}},
		{Object: map[string]any{
			"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscaler",
			"metadata": map[string]any{"name": "prototype-web"},
			"spec": map[string]any{
				"scaleTargetRef": map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "name": "prototype-web"},
				"minReplicas":    int64(2), "maxReplicas": int64(5),
				"metrics": []any{map[string]any{"type": "Resource", "resource": map[string]any{"name": "cpu", "target": map[string]any{"type": "Utilization", "averageUtilization": int64(80)}}}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "policy/v1", "kind": "PodDisruptionBudget",
			"metadata": map[string]any{"name": "prototype-web"},
			"spec":     map[string]any{"minAvailable": int64(1)},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "ServiceAccount",
			"metadata":         map[string]any{"name": "prototype-sa"},
			"imagePullSecrets": []any{map[string]any{"name": "regcred"}},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "PersistentVolumeClaim",
			"metadata": map[string]any{"name": "prototype-data"},
			"spec": map[string]any{
				"accessModes": []any{"ReadWriteOnce"},
				"resources":   map[string]any{"requests": map[string]any{"storage": "10Gi"}},
			},
		}},
		{Object: map[string]any{
			"apiVersion": "v1", "kind": "PersistentVolume",
			"metadata": map[string]any{"name": "prototype-vol"},
			"spec": map[string]any{
				"capacity":    map[string]any{"storage": "10Gi"},
				"accessModes": []any{"ReadWriteOnce"},
				"hostPath":    map[string]any{"path": "/data"},
			},
		}},
	}

	res, err := MapResources(resources, MapOptions{
		ReleaseName: "prototype",
		Strict:      true,
	})
	if err != nil {
		t.Fatalf("expected all 15 native kinds to map cleanly in strict mode, got: %v", err)
	}

	for _, section := range []string{
		"statefulSets", "daemonSets", "pods", "jobs", "cronJobs",
		"services", "ingresses", "networkPolicies", "configMaps", "secrets",
		"hpas", "pdbs", "serviceAccount", "pvcs", "pvs",
	} {
		if _, ok := res.Overlay[section]; !ok {
			t.Errorf("missing expected section %q in overlay", section)
		}
	}

	secretData := res.Overlay["secrets"].(map[string]any)["creds"].(map[string]any)["data"].(map[string]any)
	if secretData["token"] != "b64:c2VjcmV0" {
		t.Fatalf("expected b64 passthrough in secret data, got %#v", secretData)
	}
	cron := res.Overlay["cronJobs"].(map[string]any)["cleanup"].(map[string]any)
	if cron["singleOnly"] != true {
		t.Fatalf("expected concurrencyPolicy=Forbid -> singleOnly=true, got %#v", cron)
	}
	gen := res.Overlay["generic"].(map[string]any)
	if v, exists := gen["hookAnnotations"]; !exists || v != nil {
		t.Fatalf("expected generic.hookAnnotations=null for non-hook ConfigMap/Secret, got %#v", gen)
	}
}

func TestMapResourcesHTTPRouteNativeAndBaseDisablement(t *testing.T) {
	t.Parallel()

	t.Run("maps full HTTPRoute natively without triggering releasePrefix fallback", func(t *testing.T) {
		t.Parallel()

		dep := makeDeployment("prototype-web", 2, "app", "nginx:1.27.5")
		route := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata": map[string]any{
				"name":      "payments-api",
				"namespace": "prod",
				"labels": map[string]any{
					"app.kubernetes.io/managed-by": "Helm",
					"shared":                       "yes",
					"team":                         "payments",
				},
				"annotations": map[string]any{
					"shared-ann": "base",
					"expr":       "{{ $labels.app }}",
				},
			},
			"spec": map[string]any{
				"parentRefs": []any{map[string]any{"name": "main-gateway", "namespace": "gateway-system"}},
				"hostnames":  []any{"api.example.com"},
				"rules": []any{map[string]any{
					"filters": []any{map[string]any{
						"type": "RequestHeaderModifier",
						"requestHeaderModifier": map[string]any{
							"set": []any{map[string]any{"name": "X-Expr", "value": "{{ raw }}"}},
						},
					}},
					"backendRefs": []any{map[string]any{"name": "payments-svc", "port": int64(8080)}},
				}},
			},
		}}
		crossNSBeta := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1beta1",
			"kind":       "HTTPRoute",
			"metadata": map[string]any{
				"name":      "legacy-route",
				"namespace": "edge-gateway",
			},
			"spec": map[string]any{
				"hostnames":  []any{"legacy.example.com"},
				"parentRefs": []any{map[string]any{"name": "gateway", "sectionName": nil}},
			},
		}}
		bare := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "bare-route", "namespace": "prod"},
		}}

		res, err := MapResources([]*unstructured.Unstructured{dep, route, crossNSBeta, bare}, MapOptions{
			ReleaseName:     "prototype",
			RenderNamespace: "prod",
			Strict:          true,
			Base: map[string]any{
				"nuc-native-gateway": map[string]any{
					"commonLabels":      map[string]any{"shared": "yes"},
					"commonAnnotations": map[string]any{"shared-ann": "base"},
				},
			},
		})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		if _, hasPrefix := res.Overlay["releasePrefix"]; hasPrefix {
			t.Fatalf("HTTPRoute must not trigger releasePrefix fallback: %#v", res.Overlay)
		}
		gw := res.Overlay["nuc-native-gateway"].(map[string]any)
		if gw["enabled"] != true {
			t.Fatalf("expected nuc-native-gateway.enabled=true, got %#v", gw)
		}
		routes := gw["httpRoutes"].(map[string]any)

		pay := routes["payments-api"].(map[string]any)
		if _, hasNS := pay["namespace"]; hasNS {
			t.Fatalf("release-scoped HTTPRoute namespace should be omitted: %#v", pay)
		}
		if _, hasAPI := pay["apiVersion"]; hasAPI {
			t.Fatalf("default v1 apiVersion should be omitted: %#v", pay)
		}
		if !reflect.DeepEqual(pay["labels"], map[string]any{"team": "payments"}) {
			t.Fatalf("expected managed and common labels stripped, got %#v", pay["labels"])
		}
		if !reflect.DeepEqual(pay["annotations"], map[string]any{"expr": "{{ $labels.app }}"}) {
			t.Fatalf("expected common annotations stripped and literal annotation unescaped, got %#v", pay["annotations"])
		}
		filters := pay["spec"].(map[string]any)["rules"].([]any)[0].(map[string]any)["filters"].([]any)
		gotVal := filters[0].(map[string]any)["requestHeaderModifier"].(map[string]any)["set"].([]any)[0].(map[string]any)["value"]
		if gotVal != `{{ "{{" }} raw {{ "}}" }}` {
			t.Fatalf("expected spec template delimiter escaping, got %q", gotVal)
		}

		legacy := routes["legacy-route"].(map[string]any)
		if legacy["apiVersion"] != "gateway.networking.k8s.io/v1beta1" || legacy["namespace"] != "edge-gateway" {
			t.Fatalf("expected v1beta1 and cross-namespace preserved, got %#v", legacy)
		}
		if !reflect.DeepEqual(legacy["spec"], crossNSBeta.Object["spec"]) {
			t.Fatalf("expected HTTPRoute spec including explicit null, got %#v", legacy["spec"])
		}

		bareEntry := routes["bare-route"].(map[string]any)
		if len(bareEntry) != 0 {
			t.Fatalf("expected bare HTTPRoute entry to be empty map without disabled, got %#v", bareEntry)
		}
	})

	t.Run("routes reserved __helm_docs_example__ HTTPRoute to extraDeploy", func(t *testing.T) {
		t.Parallel()

		reserved := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "__helm_docs_example__"},
			"spec":       map[string]any{"hostnames": []any{"docs.example.com"}},
		}}
		res, err := MapResources([]*unstructured.Unstructured{reserved}, MapOptions{ReleaseName: "prototype"})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		if len(res.Decisions) != 1 || !res.Decisions[0].IsFallback {
			t.Fatalf("expected reserved name to fall back to extraDeploy, got %#v", res.Decisions)
		}
		if _, hasGW := res.Overlay["nuc-native-gateway"]; hasGW {
			t.Fatalf("must not emit nuc-native-gateway for fallback HTTPRoute: %#v", res.Overlay)
		}
	})

	t.Run("disables unused enabled base nuc-native-gateway without per-route nulls", func(t *testing.T) {
		t.Parallel()

		dep := makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")
		res, err := MapResources([]*unstructured.Unstructured{dep}, MapOptions{
			ReleaseName: "prototype",
			Base: map[string]any{
				"nuc-native-gateway": map[string]any{
					"enabled": true,
					"httpRoutes": map[string]any{
						"route-a": map[string]any{"spec": map[string]any{"hostnames": []any{"a.example.com"}}},
						"route-b": map[string]any{"spec": map[string]any{"hostnames": []any{"b.example.com"}}},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		gw := res.Overlay["nuc-native-gateway"].(map[string]any)
		if !reflect.DeepEqual(gw, map[string]any{"enabled": false}) {
			t.Fatalf("expected only nuc-native-gateway.enabled=false, got %#v", gw)
		}
	})

	t.Run("nullifies only extraneous base routes when subchart is active or awakened", func(t *testing.T) {
		t.Parallel()

		routeA := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "route-a"},
			"spec":       map[string]any{"hostnames": []any{"a.example.com"}},
		}}
		for _, baseEnabled := range []bool{true, false} {
			res, err := MapResources([]*unstructured.Unstructured{routeA}, MapOptions{
				ReleaseName: "prototype",
				Base: map[string]any{
					"nuc-native-gateway": map[string]any{
						"enabled": baseEnabled,
						"httpRoutes": map[string]any{
							"__helm_docs_example__": map[string]any{"spec": map[string]any{}},
							"route-a":               map[string]any{"spec": map[string]any{"hostnames": []any{"a.example.com"}}},
							"route-b":               map[string]any{"spec": map[string]any{"hostnames": []any{"b.example.com"}}},
						},
						"gateways": map[string]any{
							"extra-gw": map[string]any{"spec": map[string]any{}},
						},
					},
				},
			})
			if err != nil {
				t.Fatalf("MapResources (baseEnabled=%v) failed: %v", baseEnabled, err)
			}
			gw := res.Overlay["nuc-native-gateway"].(map[string]any)
			routes := gw["httpRoutes"].(map[string]any)
			if _, hasA := routes["route-a"].(map[string]any); !hasA {
				t.Fatalf("expected mapped route-a preserved, got %#v", routes)
			}
			if val, exists := routes["route-b"]; !exists || val != nil {
				t.Fatalf("expected extraneous route-b: null, got %#v", routes)
			}
			if _, hasDoc := routes["__helm_docs_example__"]; hasDoc {
				t.Fatalf("must not nullify __helm_docs_example__: %#v", routes)
			}
			gws := gw["gateways"].(map[string]any)
			if val, exists := gws["extra-gw"]; !exists || val != nil {
				t.Fatalf("expected extraneous gateways.extra-gw: null, got %#v", gws)
			}
		}
	})
}

func TestMapResourcesVMServiceScrapeAndOutOfScopeFields(t *testing.T) {
	t.Parallel()

	t.Run("maps VMServiceScrape with common metadata subtraction, apiVersion override, and key disambiguation", func(t *testing.T) {
		t.Parallel()

		cross := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "operator.victoriametrics.com/v1beta1",
			"kind":       "VMServiceScrape",
			"metadata":   map[string]any{"name": "metrics", "namespace": "monitoring"},
			"spec":       map[string]any{"endpoints": []any{map[string]any{"port": "metrics"}}},
		}}
		rel := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "operator.victoriametrics.com/v1beta1",
			"kind":       "VMServiceScrape",
			"metadata": map[string]any{
				"name":        "metrics",
				"namespace":   "prod",
				"labels":      map[string]any{"shared": "base", "team": "pay"},
				"annotations": map[string]any{"shared-ann": "base", "expr": "{{ $labels.app }}"},
			},
			"spec": map[string]any{
				"endpoints": []any{map[string]any{"port": "metrics", "path": "{{ $labels.app }}"}},
			},
		}}

		res, err := MapResources([]*unstructured.Unstructured{cross, rel}, MapOptions{
			ReleaseName:     "prototype",
			RenderNamespace: "prod",
			Strict:          true,
			Base: map[string]any{
				"nuc-victoria-metrics": map[string]any{
					"enabled":           true,
					"apiVersions":       map[string]any{"vmServiceScrape": "operator.victoriametrics.com/v1"},
					"commonLabels":      map[string]any{"shared": "base"},
					"commonAnnotations": map[string]any{"shared-ann": "base"},
					"vmServiceScrapes":  map[string]any{"stale": map[string]any{"name": "stale"}},
					"vmRules":           map[string]any{"extra-rule": map[string]any{"name": "extra-rule"}},
				},
			},
		})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		if _, hasPrefix := res.Overlay["releasePrefix"]; hasPrefix {
			t.Fatalf("VMServiceScrape must not trigger releasePrefix fallback: %#v", res.Overlay)
		}
		vm := res.Overlay["nuc-victoria-metrics"].(map[string]any)
		scrapes := vm["vmServiceScrapes"].(map[string]any)

		gotRel := scrapes["metrics"].(map[string]any)
		if gotRel["name"] != "metrics" || gotRel["apiVersion"] != "operator.victoriametrics.com/v1beta1" {
			t.Fatalf("unexpected release-scoped entry: %#v", gotRel)
		}
		if !reflect.DeepEqual(gotRel["labels"], map[string]any{"team": "pay"}) || !reflect.DeepEqual(gotRel["annotations"], map[string]any{"expr": "{{ $labels.app }}"}) {
			t.Fatalf("unexpected labels/annotations: %#v", gotRel)
		}
		if gotPath := gotRel["spec"].(map[string]any)["endpoints"].([]any)[0].(map[string]any)["path"]; gotPath != "{{ $labels.app }}" {
			t.Fatalf("spec must not escape template delimiters, got %q", gotPath)
		}
		gotCross := scrapes["monitoring-metrics"].(map[string]any)
		if gotCross["name"] != "metrics" || gotCross["namespace"] != "monitoring" {
			t.Fatalf("unexpected cross-namespace entry: %#v", gotCross)
		}
		if val, ok := scrapes["stale"]; !ok || val != nil {
			t.Fatalf("expected stale vmServiceScrape nullified: %#v", scrapes)
		}
		if val, ok := vm["vmRules"].(map[string]any)["extra-rule"]; !ok || val != nil {
			t.Fatalf("expected extraneous vmRule nullified: %#v", vm["vmRules"])
		}
	})

	t.Run("disables unused base nuc-victoria-metrics without per-entry nulls", func(t *testing.T) {
		t.Parallel()

		res, err := MapResources([]*unstructured.Unstructured{makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")}, MapOptions{
			ReleaseName: "prototype",
			Base: map[string]any{
				"nuc-victoria-metrics": map[string]any{
					"enabled":          true,
					"vmServiceScrapes": map[string]any{"s": map[string]any{"name": "s"}},
				},
			},
		})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		if !reflect.DeepEqual(res.Overlay["nuc-victoria-metrics"], map[string]any{"enabled": false}) {
			t.Fatalf("expected only enabled=false, got %#v", res.Overlay["nuc-victoria-metrics"])
		}
	})

	t.Run("maps newly supported workload and container fields natively", func(t *testing.T) {
		t.Parallel()

		sts := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "StatefulSet",
			"metadata":   map[string]any{"name": "prototype-db"},
			"spec": map[string]any{
				"replicas":            int64(1),
				"serviceName":         "prototype-db",
				"podManagementPolicy": "Parallel",
				"selector":            map[string]any{"matchLabels": map[string]any{"app.kubernetes.io/name": "prototype", "app.kubernetes.io/instance": "prototype"}},
				"template": map[string]any{
					"spec": map[string]any{
						"enableServiceLinks": false,
						"restartPolicy":      "Always",
						"initContainers": []any{
							map[string]any{
								"name":                     "sidecar",
								"image":                    "busybox:1.36",
								"restartPolicy":            "Always",
								"terminationMessagePath":   "/dev/init-log",
								"terminationMessagePolicy": "FallbackToLogsOnError",
							},
						},
						"containers": []any{
							map[string]any{
								"name":                     "app",
								"image":                    "nginx:1.27.5",
								"restartPolicy":            "OnFailure",
								"terminationMessagePath":   "/dev/app-log",
								"terminationMessagePolicy": "File",
							},
						},
					},
				},
			},
		}}

		res, err := MapResources([]*unstructured.Unstructured{sts}, MapOptions{ReleaseName: "prototype", Strict: true})
		if err != nil {
			t.Fatalf("MapResources failed: %v", err)
		}
		entry := res.Overlay["statefulSets"].(map[string]any)["db"].(map[string]any)
		if entry["podManagementPolicy"] != "Parallel" || entry["enableServiceLinks"] != false || entry["restartPolicy"] != "Always" {
			t.Fatalf("unexpected StatefulSet fields: %#v", entry)
		}
		initC := entry["initContainers"].(map[string]any)["sidecar"].(map[string]any)
		if initC["restartPolicy"] != "Always" || initC["terminationMessagePath"] != "/dev/init-log" || initC["terminationMessagePolicy"] != "FallbackToLogsOnError" {
			t.Fatalf("unexpected initContainer fields: %#v", initC)
		}
		mainC := entry["containers"].(map[string]any)["app"].(map[string]any)
		if mainC["restartPolicy"] != "OnFailure" || mainC["terminationMessagePath"] != "/dev/app-log" || mainC["terminationMessagePolicy"] != "File" {
			t.Fatalf("unexpected main container fields: %#v", mainC)
		}
	})

	t.Run("keeps unsupported container fields out of scope", func(t *testing.T) {
		t.Parallel()

		dep := makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")
		containers, _, _ := unstructured.NestedSlice(dep.Object, "spec", "template", "spec", "containers")
		containers[0].(map[string]any)["workingDir"] = "/app"
		_ = unstructured.SetNestedSlice(dep.Object, containers, "spec", "template", "spec", "containers")

		if _, err := MapResources([]*unstructured.Unstructured{dep}, MapOptions{ReleaseName: "prototype", Strict: true}); err == nil {
			t.Fatal("expected strict error for unsupported container workingDir")
		}
	})
}

func TestBuildExtraDeployBaseline(t *testing.T) {
	t.Parallel()

	dep := makeDeployment("web", 2, "app", "nginx:1.27.5")
	dep.SetNamespace("prod")
	dep.SetUID("live-uid")
	dep.SetAnnotations(map[string]string{
		"expr":                              "{{ $labels.app }}",
		"deployment.kubernetes.io/revision": "7",
	})
	crossNS := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      "shared",
			"namespace": "istio-system",
		},
		"data": map[string]any{"k": "v"},
	}}
	crd := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "monitoring.coreos.com/v1",
		"kind":       "PodMonitor",
		"metadata": map[string]any{
			"name":      "web",
			"namespace": "prod",
		},
		"spec": map[string]any{"selector": map[string]any{}},
	}}

	base := map[string]any{
		"deployments": map[string]any{
			"legacy": map[string]any{"replicas": 1},
			"off":    map[string]any{"disabled": true},
		},
		"envs": map[string]any{"A": "1"},
		"extraDeploy": map[string]any{
			"deployment-web": "collision-in-base",
			"inactive-cond":  "{{- if .Values.enabled }}...{{- end }}",
		},
		"nuc-native-gateway": map[string]any{
			"enabled": true,
			"httpRoutes": map[string]any{
				"r1": map[string]any{},
			},
		},
	}

	res, err := BuildExtraDeployBaseline([]*unstructured.Unstructured{dep, crossNS, crd}, BaselineOptions{
		RenderNamespace: "prod",
		Base:            base,
	})
	if err != nil {
		t.Fatalf("BuildExtraDeployBaseline failed: %v", err)
	}
	if len(res.Decisions) != 3 {
		t.Fatalf("expected 3 baseline decisions, got %d: %#v", len(res.Decisions), res.Decisions)
	}

	extra := res.Overlay["extraDeploy"].(map[string]any)
	// Base extraDeploy entries are all nullified without synthetic probes; colliding input key gets -2 suffix.
	if val, exists := extra["deployment-web"]; !exists || val != nil {
		t.Fatalf("expected base extraDeploy.deployment-web to be nullified, got exists=%v val=%#v", exists, val)
	}
	if val, exists := extra["inactive-cond"]; !exists || val != nil {
		t.Fatalf("expected base extraDeploy.inactive-cond to be nullified, got exists=%v val=%#v", exists, val)
	}
	depObj, ok := extra["deployment-web-2"].(map[string]any)
	if !ok {
		t.Fatalf("expected input deployment under deployment-web-2 to avoid base key collision, got %#v", extra)
	}
	depMeta := depObj["metadata"].(map[string]any)
	if _, hasNS := depMeta["namespace"]; hasNS {
		t.Fatalf("release-scoped namespace should be stripped: %#v", depMeta)
	}
	if _, hasUID := depMeta["uid"]; hasUID {
		t.Fatalf("runtime uid should be stripped: %#v", depMeta)
	}
	if got := depMeta["annotations"].(map[string]any)["expr"]; got != `{{ "{{" }} $labels.app {{ "}}" }}` {
		t.Fatalf("expected escaped template expression, got %#v", got)
	}

	crossObj, ok := extra["configmap-shared-istio-system"].(map[string]any)
	if !ok || crossObj["metadata"].(map[string]any)["namespace"] != "istio-system" {
		t.Fatalf("expected cross-namespace ConfigMap preserved, got %#v", extra)
	}
	if _, ok := extra["podmonitor-web"].(map[string]any); !ok {
		t.Fatalf("expected PodMonitor in extraDeploy, got %#v", extra)
	}

	// Base resources and subcharts disabled cleanly.
	if disabled, found, _ := unstructured.NestedBool(res.Overlay, "deployments", "legacy", "disabled"); !found || !disabled {
		t.Fatalf("expected deployments.legacy.disabled=true, got %#v", res.Overlay["deployments"])
	}
	if _, exists, _ := unstructured.NestedFieldNoCopy(res.Overlay, "deployments", "off"); exists {
		t.Fatalf("already-disabled deployments.off must not be emitted: %#v", res.Overlay["deployments"])
	}
	if val, exists := res.Overlay["envs"]; !exists || val != nil {
		t.Fatalf("expected envs: null, got exists=%v val=%#v", exists, val)
	}
	if enabled, found, _ := unstructured.NestedBool(res.Overlay, "nuc-native-gateway", "enabled"); !found || enabled {
		t.Fatalf("expected nuc-native-gateway.enabled=false, got %#v", res.Overlay["nuc-native-gateway"])
	}
}

func TestMapResourcesPreservedBaseKeysAndExternalWorkloadChecksum(t *testing.T) {
	t.Parallel()

	cm := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"name": "prototype-cfg"},
		"data":       map[string]any{"K": "V"},
	}}
	base := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{"replicas": 2},
			"old": map[string]any{"replicas": 1},
		},
		"envs": map[string]any{"A": "1"},
		"imagePullSecrets": map[string]any{
			"reg":  map[string]any{"auth": "x"},
			"drop": map[string]any{"auth": "y"},
		},
		"nuc-native-gateway": map[string]any{
			"enabled": true,
			"httpRoutes": map[string]any{
				"keep": map[string]any{},
				"drop": map[string]any{},
			},
		},
	}

	res, err := MapResources([]*unstructured.Unstructured{cm}, MapOptions{
		ReleaseName: "prototype",
		Base:        base,
		PreservedBaseKeys: map[string]map[string]bool{
			"deployments":      {"web": true},
			"imagePullSecrets": {"reg": true},
		},
		PreservedSubchartKeys: map[string]map[string]map[string]bool{
			"nuc-native-gateway": {
				"httpRoutes": {"keep": true},
			},
		},
		PreservedTopSections: map[string]bool{
			"envs": true,
		},
		HasExternalWorkloadWithoutChecksum: true,
		Strict:                             true,
	})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}

	if _, exists, _ := unstructured.NestedFieldNoCopy(res.Overlay, "deployments", "web"); exists {
		t.Fatalf("preserved deployments.web must not be disabled: %#v", res.Overlay["deployments"])
	}
	if disabled, found, _ := unstructured.NestedBool(res.Overlay, "deployments", "old", "disabled"); !found || !disabled {
		t.Fatalf("expected unpreserved deployments.old disabled: %#v", res.Overlay["deployments"])
	}
	if _, exists := res.Overlay["envs"]; exists {
		t.Fatalf("preserved envs must not be nullified: %#v", res.Overlay["envs"])
	}
	ips := res.Overlay["imagePullSecrets"].(map[string]any)
	if _, exists := ips["reg"]; exists {
		t.Fatalf("preserved imagePullSecrets.reg must not be nullified: %#v", ips)
	}
	if val, exists := ips["drop"]; !exists || val != nil {
		t.Fatalf("expected unpreserved imagePullSecrets.drop nullified: %#v", ips)
	}
	gw := res.Overlay["nuc-native-gateway"].(map[string]any)
	if _, hasEnabled := gw["enabled"]; hasEnabled {
		t.Fatalf("subchart with preserved route must stay enabled: %#v", gw)
	}
	routes := gw["httpRoutes"].(map[string]any)
	if _, hasKeep := routes["keep"]; hasKeep {
		t.Fatalf("preserved route must not be nullified: %#v", routes)
	}
	if val, hasDrop := routes["drop"]; !hasDrop || val != nil {
		t.Fatalf("expected unpreserved route nullified: %#v", routes)
	}
	autoChecksum, found, _ := unstructured.NestedBool(res.Overlay, "generic", "autoRolloutChecksums")
	if !found || autoChecksum {
		t.Fatalf("expected generic.autoRolloutChecksums=false for external adopted workload, got found=%v val=%v", found, autoChecksum)
	}
}

func TestBuildAdoptCandidatesFromCUE(t *testing.T) {
	t.Parallel()

	base := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{"replicas": 2},
			"old": map[string]any{"replicas": 1},
			"off": map[string]any{"disabled": true},
		},
		"envs": map[string]any{"A": "1"},
		"extraDeploy": map[string]any{
			"base-pm": "manifest",
		},
		"nuc-native-gateway": map[string]any{
			"enabled": true,
			"httpRoutes": map[string]any{
				"__helm_docs_example__": map[string]any{},
				"route-a":               map[string]any{},
				"route-b":               map[string]any{},
			},
		},
	}

	currentOverlay := map[string]any{
		"extraDeploy": map[string]any{
			"base-pm":                  nil,
			"deployment-prototype-web": map[string]any{"kind": "Deployment"},
			"httproute-route-a":        map[string]any{"kind": "HTTPRoute"},
		},
	}

	cands, err := BuildAdoptCandidates(AdoptCandidatesOptions{
		Base:           base,
		CurrentOverlay: currentOverlay,
		TargetKind:     "Deployment",
		TargetName:     "prototype-web",
		RemoveExtraKey: "deployment-prototype-web",
	})
	if err != nil {
		t.Fatalf("BuildAdoptCandidates(Deployment) failed: %v", err)
	}
	if len(cands) != 3 {
		t.Fatalf("expected 3 Deployment candidates (web, old, extraDeploy.base-pm), got %d: %#v", len(cands), cands)
	}
	// Name-matching deployments.web should be prioritized first.
	if cands[0].Section != "deployments" || cands[0].Key != "web" {
		t.Fatalf("expected deployments.web prioritized first, got %#v", cands[0])
	}
	if _, hasWeb, _ := unstructured.NestedFieldNoCopy(cands[0].Overlay, "deployments", "web"); hasWeb {
		t.Fatalf("candidate overlay must not disable adopted deployments.web: %#v", cands[0].Overlay)
	}
	if disabled, found, _ := unstructured.NestedBool(cands[0].Overlay, "deployments", "old", "disabled"); !found || !disabled {
		t.Fatalf("candidate overlay must keep deployments.old disabled: %#v", cands[0].Overlay)
	}

	subCands, err := BuildAdoptCandidates(AdoptCandidatesOptions{
		Base:           base,
		CurrentOverlay: currentOverlay,
		TargetKind:     "HTTPRoute",
		TargetName:     "route-a",
		RemoveExtraKey: "httproute-route-a",
	})
	if err != nil {
		t.Fatalf("BuildAdoptCandidates(HTTPRoute) failed: %v", err)
	}
	if len(subCands) != 3 {
		t.Fatalf("expected 3 HTTPRoute candidates (route-a, route-b, extraDeploy.base-pm), got %d: %#v", len(subCands), subCands)
	}
	if subCands[0].Subchart != "nuc-native-gateway" || subCands[0].Collection != "httpRoutes" || subCands[0].Key != "route-a" {
		t.Fatalf("expected route-a prioritized first, got %#v", subCands[0])
	}
	gw := subCands[0].Overlay["nuc-native-gateway"].(map[string]any)
	if _, hasEnabled := gw["enabled"]; hasEnabled {
		t.Fatalf("CUE #DisableBase should keep subchart enabled when route-a is adopted: %#v", gw)
	}
	routes := gw["httpRoutes"].(map[string]any)
	if _, hasA := routes["route-a"]; hasA {
		t.Fatalf("adopted route-a must not be nullified: %#v", routes)
	}
	if val, hasB := routes["route-b"]; !hasB || val != nil {
		t.Fatalf("expected extraneous route-b nullified by #DisableBase: %#v", routes)
	}
	if _, hasExample := routes["__helm_docs_example__"]; hasExample {
		t.Fatalf("reserved __helm_docs_example__ must not be emitted: %#v", routes)
	}
}
