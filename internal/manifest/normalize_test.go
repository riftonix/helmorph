package manifest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestNormalizeResourceStripsRuntimeAndNXSLabelsPreservesSelectors(t *testing.T) {
	t.Parallel()

	src := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":              "prototype-web",
			"namespace":         "prod",
			"uid":               "1234-5678",
			"resourceVersion":   "999",
			"generation":        int64(3),
			"creationTimestamp": "2026-12-01T00:00:00Z",
			"managedFields":     []any{map[string]any{"manager": "helm"}},
			"selfLink":          "/apis/apps/v1/namespaces/prod/deployments/prototype-web",
			"finalizers":        []any{},
			"labels": map[string]any{
				"app.kubernetes.io/name":       "legacy",
				"app.kubernetes.io/instance":   "prototype",
				"helm.sh/chart":                "legacy-1.0.0",
				"app.kubernetes.io/managed-by": "Helm",
				"app.kubernetes.io/version":    "2.0",
				"custom-label":                 "keep-me",
			},
			"annotations": map[string]any{
				"deployment.kubernetes.io/revision":                "7",
				"kubectl.kubernetes.io/last-applied-configuration": "{}",
				"meta.helm.sh/release-name":                        "prototype",
				"meta.helm.sh/release-namespace":                   "prod",
				"custom-ann":                                       "keep-me",
			},
		},
		"spec": map[string]any{
			"replicas":                float64(3),
			"progressDeadlineSeconds": int64(600),
			"selector": map[string]any{
				"matchLabels": map[string]any{
					"app.kubernetes.io/name":     "prototype",
					"app.kubernetes.io/instance": "prototype",
					"app":                        "web",
				},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels": map[string]any{
						"app.kubernetes.io/name":       "legacy",
						"app.kubernetes.io/instance":   "prototype",
						"helm.sh/chart":                "legacy-1.0.0",
						"app.kubernetes.io/managed-by": "Helm",
						"app.kubernetes.io/version":    "2.0",
						"app":                          "web",
					},
					"annotations": nil,
				},
				"spec": map[string]any{
					"containers": []any{
						map[string]any{
							"name":            "app",
							"image":           "nginx:1.27.5",
							"imagePullPolicy": "IfNotPresent",
							"volumeMounts":    []any{},
							"env":             []any{},
						},
					},
					"initContainers": []any{
						map[string]any{
							"name":            "init",
							"image":           "busybox:1.36",
							"imagePullPolicy": "IfNotPresent",
							"volumeMounts":    []any{},
						},
					},
					"volumes": []any{},
				},
			},
		},
		"status": map[string]any{
			"availableReplicas": int64(3),
		},
	}}

	origReplicas := src.Object["spec"].(map[string]any)["replicas"]
	got := NormalizeResource(src, "prod")

	// Ensure original input was not mutated.
	if _, hasStatus := src.Object["status"]; !hasStatus {
		t.Fatal("NormalizeResource mutated original status")
	}
	if src.Object["spec"].(map[string]any)["replicas"] != origReplicas {
		t.Fatal("NormalizeResource mutated original replicas")
	}

	want := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":        "prototype-web",
			"labels":      map[string]any{"custom-label": "keep-me"},
			"annotations": map[string]any{"custom-ann": "keep-me"},
		},
		"spec": map[string]any{
			"replicas": int64(3),
			"selector": map[string]any{
				"matchLabels": map[string]any{
					"app.kubernetes.io/name":     "prototype",
					"app.kubernetes.io/instance": "prototype",
					"app":                        "web",
				},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels": map[string]any{"app": "web"},
				},
				"spec": map[string]any{
					"containers": []any{
						map[string]any{
							"name":  "app",
							"image": "nginx:1.27.5",
						},
					},
					"initContainers": []any{
						map[string]any{
							"name":  "init",
							"image": "busybox:1.36",
						},
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got.Object); diff != "" {
		t.Fatalf("normalized Deployment mismatch (-want +got):\n%s", diff)
	}
}

func TestNormalizeResourceNamespaceHandling(t *testing.T) {
	t.Parallel()

	t.Run("release-scoped namespace normalized away", func(t *testing.T) {
		t.Parallel()
		res := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata":   map[string]any{"name": "cfg", "namespace": "prod"},
			"data":       map[string]any{},
		}}
		got := NormalizeResource(res, "prod")
		if got.GetNamespace() != "" {
			t.Fatalf("expected empty normalized namespace, got %q", got.GetNamespace())
		}
		if _, hasData := got.Object["data"]; hasData {
			t.Fatalf("expected empty data map to be stripped")
		}
	})

	t.Run("cross-namespace preserved", func(t *testing.T) {
		t.Parallel()
		res := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata":   map[string]any{"name": "cfg", "namespace": "istio-system"},
		}}
		got := NormalizeResource(res, "prod")
		if got.GetNamespace() != "istio-system" {
			t.Fatalf("expected cross-namespace istio-system to be preserved, got %q", got.GetNamespace())
		}
	})
}

func TestNormalizeResourceKindDefaults(t *testing.T) {
	t.Parallel()

	t.Run("Service port TCP default removed, UDP preserved", func(t *testing.T) {
		t.Parallel()
		svc := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Service",
			"metadata":   map[string]any{"name": "api", "namespace": "default"},
			"spec": map[string]any{
				"ports": []any{
					map[string]any{"name": "http", "port": int64(80), "protocol": "TCP"},
					map[string]any{"name": "dns", "port": int64(53), "protocol": "UDP"},
				},
			},
		}}
		got := NormalizeResource(svc, "default")
		ports := got.Object["spec"].(map[string]any)["ports"].([]any)
		if _, hasProto := ports[0].(map[string]any)["protocol"]; hasProto {
			t.Fatal("expected TCP protocol to be removed")
		}
		if ports[1].(map[string]any)["protocol"] != "UDP" {
			t.Fatal("expected UDP protocol to be preserved")
		}
	})

	t.Run("Ingress pathType Prefix removed, Exact preserved", func(t *testing.T) {
		t.Parallel()
		ing := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata":   map[string]any{"name": "web"},
			"spec": map[string]any{
				"rules": []any{
					map[string]any{
						"host": "example.com",
						"http": map[string]any{
							"paths": []any{
								map[string]any{"path": "/", "pathType": "Prefix"},
								map[string]any{"path": "/health", "pathType": "Exact"},
							},
						},
					},
				},
			},
		}}
		got := NormalizeResource(ing, "default")
		paths := got.Object["spec"].(map[string]any)["rules"].([]any)[0].(map[string]any)["http"].(map[string]any)["paths"].([]any)
		if _, has := paths[0].(map[string]any)["pathType"]; has {
			t.Fatal("expected Prefix pathType to be removed")
		}
		if paths[1].(map[string]any)["pathType"] != "Exact" {
			t.Fatal("expected Exact pathType to be preserved")
		}
	})

	t.Run("Job pod template name matching Job name removed", func(t *testing.T) {
		t.Parallel()
		job := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "batch/v1",
			"kind":       "Job",
			"metadata":   map[string]any{"name": "migrate"},
			"spec": map[string]any{
				"template": map[string]any{
					"metadata": map[string]any{
						"name":   "migrate",
						"labels": map[string]any{"app.kubernetes.io/name": "prototype"},
					},
					"spec": map[string]any{
						"containers": []any{
							map[string]any{"name": "run", "image": "busybox:1.36", "imagePullPolicy": "Always"},
						},
					},
				},
			},
		}}
		got := NormalizeResource(job, "default")
		tmpl := got.Object["spec"].(map[string]any)["template"].(map[string]any)
		if _, hasMeta := tmpl["metadata"]; hasMeta {
			t.Fatalf("expected empty template.metadata to be removed, got %#v", tmpl["metadata"])
		}
		c := tmpl["spec"].(map[string]any)["containers"].([]any)[0].(map[string]any)
		if c["imagePullPolicy"] != "Always" {
			t.Fatalf("expected non-default imagePullPolicy Always to be preserved, got %v", c["imagePullPolicy"])
		}
	})

	t.Run("non-default progressDeadlineSeconds preserved", func(t *testing.T) {
		t.Parallel()
		dep := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata":   map[string]any{"name": "web"},
			"spec":       map[string]any{"progressDeadlineSeconds": int64(300)},
		}}
		got := NormalizeResource(dep, "default")
		if got.Object["spec"].(map[string]any)["progressDeadlineSeconds"] != int64(300) {
			t.Fatal("expected non-default progressDeadlineSeconds 300 to be preserved")
		}
	})

	t.Run("workload template namespace normalization", func(t *testing.T) {
		t.Parallel()

		jobWithNS := func(parentNS string, tmplNS any) *unstructured.Unstructured {
			return &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "batch/v1",
				"kind":       "Job",
				"metadata":   map[string]any{"name": "migrate", "namespace": parentNS},
				"spec": map[string]any{
					"template": map[string]any{
						"metadata": map[string]any{"name": "migrate", "namespace": tmplNS},
						"spec":     map[string]any{"containers": []any{map[string]any{"name": "c", "image": "busybox:1.36"}}},
					},
				},
			}}
		}
		for _, ns := range []any{"prod", "", nil} {
			got := NormalizeResource(jobWithNS("prod", ns), "prod")
			if _, hasMeta := got.Object["spec"].(map[string]any)["template"].(map[string]any)["metadata"]; hasMeta {
				t.Fatalf("expected redundant template namespace %#v removed, got %#v", ns, got.Object)
			}
		}

		// Non-matching template namespace and cross-namespace parent must be preserved.
		if got := NormalizeResource(jobWithNS("prod", "other-ns"), "prod"); got.Object["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["namespace"] != "other-ns" {
			t.Fatalf("expected non-matching template namespace preserved: %#v", got.Object)
		}
		if got := NormalizeResource(jobWithNS("other-ns", "prod"), "prod"); got.GetNamespace() != "other-ns" || got.Object["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["namespace"] != "prod" {
			t.Fatalf("expected cross-namespace parent and template namespace preserved: %#v", got.Object)
		}

		// CronJob strips redundant release-namespace from both jobTemplate.metadata and template.metadata.
		cj := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "batch/v1",
			"kind":       "CronJob",
			"metadata":   map[string]any{"name": "sync", "namespace": "prod"},
			"spec": map[string]any{
				"schedule": "0 * * * *",
				"jobTemplate": map[string]any{
					"metadata": map[string]any{"namespace": "prod"},
					"spec": map[string]any{
						"template": map[string]any{
							"metadata": map[string]any{"namespace": "prod"},
							"spec":     map[string]any{"containers": []any{map[string]any{"name": "c", "image": "busybox:1.36"}}},
						},
					},
				},
			},
		}}
		jt := NormalizeResource(cj, "prod").Object["spec"].(map[string]any)["jobTemplate"].(map[string]any)
		if _, hasJT := jt["metadata"]; hasJT {
			t.Fatalf("expected CronJob jobTemplate.metadata removed: %#v", jt)
		}
		if _, hasPod := jt["spec"].(map[string]any)["template"].(map[string]any)["metadata"]; hasPod {
			t.Fatalf("expected CronJob pod template.metadata removed: %#v", jt)
		}
	})
}

func TestCanonicalizeValueNonMutating(t *testing.T) {
	t.Parallel()

	inner := map[string]any{"port": int(8080), "weight": float64(5), "ratio": float64(1.5)}
	slice := []any{inner, uint32(42)}
	input := map[string]any{"items": slice, "count": int32(3)}

	got := CanonicalizeValue(input)
	want := map[string]any{
		"items": []any{
			map[string]any{"port": int64(8080), "weight": int64(5), "ratio": float64(1.5)},
			int64(42),
		},
		"count": int64(3),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("CanonicalizeValue mismatch (-want +got):\n%s", diff)
	}

	// Verify input maps and slices were not mutated in place.
	if _, ok := inner["port"].(int); !ok {
		t.Fatalf("expected input inner[port] to remain int, got %T", inner["port"])
	}
	if _, ok := slice[1].(uint32); !ok {
		t.Fatalf("expected input slice[1] to remain uint32, got %T", slice[1])
	}
	if _, ok := input["count"].(int32); !ok {
		t.Fatalf("expected input count to remain int32, got %T", input["count"])
	}
}
