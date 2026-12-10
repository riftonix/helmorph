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

func TestVerify(t *testing.T) {
	t.Parallel()

	base := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata":   map[string]any{"name": "web", "namespace": "default"},
		"spec":       map[string]any{"replicas": int64(2)},
		"status":     map[string]any{"availableReplicas": int64(2)},
	}}
	rendered := base.DeepCopy()
	delete(rendered.Object, "status")

	if err := Verify(base, []*unstructured.Unstructured{rendered}); err != nil {
		t.Fatalf("expected match ignoring status, got %v", err)
	}

	changed := rendered.DeepCopy()
	changed.Object["spec"].(map[string]any)["replicas"] = int64(3)
	err := Verify(base, []*unstructured.Unstructured{changed})
	if err == nil || !strings.Contains(err.Error(), "spec.replicas") {
		t.Fatalf("expected spec.replicas mismatch, got %v", err)
	}
}
