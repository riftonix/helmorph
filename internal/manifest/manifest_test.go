package manifest

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDecode(t *testing.T) {
	t.Parallel()

	docs := []byte(`---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: prod
---
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: prod
`)
	resources, err := Decode(docs)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if len(resources) != 2 {
		t.Fatalf("expected 2 resources, got %d", len(resources))
	}
	if got := Identity(resources[0]); got != "apps/v1 prod/web Deployment" {
		t.Fatalf("unexpected identity: %q", got)
	}
}

func TestValidateNamespace(t *testing.T) {
	t.Parallel()

	okRes := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"namespace": "prod"},
	}}
	if err := ValidateNamespace(okRes); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	badRes := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"namespace": int64(42)},
	}}
	if err := ValidateNamespace(badRes); err == nil || !strings.Contains(err.Error(), "must be a string") {
		t.Fatalf("expected non-string namespace error, got %v", err)
	}
}

func TestVerifySetMultiResourceAndNormalization(t *testing.T) {
	t.Parallel()

	inputDep := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":            "prototype-web",
			"uid":             "abc-123",
			"resourceVersion": "42",
			"labels": map[string]any{
				"helm.sh/chart":              "legacy-1.0.0",
				"app.kubernetes.io/instance": "prototype",
			},
		},
		"spec": map[string]any{
			"replicas": int64(2),
			"selector": map[string]any{
				"matchLabels": map[string]any{"app": "web"},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels": map[string]any{"app": "web"},
				},
				"spec": map[string]any{
					"containers": []any{
						map[string]any{"name": "app", "image": "nginx:1.27.5"},
					},
				},
			},
		},
		"status": map[string]any{"availableReplicas": int64(2)},
	}}

	inputSvc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata":   map[string]any{"name": "prototype-web"},
		"spec": map[string]any{
			"selector": map[string]any{"app": "web"},
			"ports":    []any{map[string]any{"name": "http", "port": int64(80)}},
		},
	}}

	renderedDep := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      "prototype-web",
			"namespace": "prod",
			"labels": map[string]any{
				"app.kubernetes.io/name":       "prototype",
				"app.kubernetes.io/instance":   "prototype",
				"helm.sh/chart":                "nxs-universal-chart-3.2.5",
				"app.kubernetes.io/managed-by": "Helm",
				"app.kubernetes.io/version":    "v1",
			},
			"annotations": nil,
		},
		"spec": map[string]any{
			"replicas":                int64(2),
			"progressDeadlineSeconds": int64(600),
			"selector": map[string]any{
				"matchLabels": map[string]any{"app": "web"},
			},
			"template": map[string]any{
				"metadata": map[string]any{
					"labels": map[string]any{
						"app.kubernetes.io/name":     "prototype",
						"app.kubernetes.io/instance": "prototype",
						"app":                        "web",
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
						},
					},
					"volumes": []any{},
				},
			},
		},
	}}

	renderedSvc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata": map[string]any{
			"name":      "prototype-web",
			"namespace": "prod",
			"labels": map[string]any{
				"helm.sh/chart": "nxs-universal-chart-3.2.5",
			},
		},
		"spec": map[string]any{
			"selector": map[string]any{"app": "web"},
			"ports":    []any{map[string]any{"name": "http", "port": int64(80), "protocol": "TCP"}},
		},
	}}

	report := VerifySet(
		[]*unstructured.Unstructured{inputDep, inputSvc},
		[]*unstructured.Unstructured{renderedSvc, renderedDep},
		"prod",
	)
	if !report.OK() {
		t.Fatalf("expected multi-resource normalized match, got: %v", report.Err())
	}
}

func TestVerifySetStructuredMismatches(t *testing.T) {
	t.Parallel()

	dep := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata":   map[string]any{"name": "web", "namespace": "default"},
		"spec": map[string]any{
			"replicas": int64(2),
			"selector": map[string]any{"matchLabels": map[string]any{"app": "web"}},
		},
	}}
	svc := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata":   map[string]any{"name": "api", "namespace": "default"},
	}}
	extra := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata":   map[string]any{"name": "extra", "namespace": "default"},
	}}

	t.Run("missing, unexpected, duplicate, and selector diff", func(t *testing.T) {
		t.Parallel()
		changedDep := dep.DeepCopy()
		changedDep.Object["spec"].(map[string]any)["selector"].(map[string]any)["matchLabels"].(map[string]any)["app.kubernetes.io/name"] = "prototype"

		report := VerifySet(
			[]*unstructured.Unstructured{dep, svc},
			[]*unstructured.Unstructured{changedDep, extra, extra.DeepCopy()},
			"default",
		)
		if report.OK() {
			t.Fatal("expected mismatches")
		}
		seenKinds := map[MismatchKind]bool{}
		for _, m := range report.Mismatches {
			seenKinds[m.Kind] = true
		}
		for _, want := range []MismatchKind{MismatchMissing, MismatchUnexpected, MismatchDuplicate, MismatchDiff} {
			if !seenKinds[want] {
				t.Fatalf("expected mismatch kind %q in %+v", want, report.Mismatches)
			}
		}
		errMsg := report.Err().Error()
		for _, substr := range []string{
			"spec.selector.matchLabels.app.kubernetes.io/name",
			"missing v1 default/api Service",
			"unexpected resource v1 default/extra ConfigMap",
			"unexpected duplicate resource v1 default/extra ConfigMap",
		} {
			if !strings.Contains(errMsg, substr) {
				t.Fatalf("expected error to contain %q, got %q", substr, errMsg)
			}
		}
	})
}
