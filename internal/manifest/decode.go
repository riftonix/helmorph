package manifest

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
)

// Decode reads all non-empty YAML or JSON documents as unstructured Kubernetes resources.
func Decode(data []byte) ([]*unstructured.Unstructured, error) {
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	var resources []*unstructured.Unstructured
	for document := 1; ; document++ {
		resource := &unstructured.Unstructured{}
		err := decoder.Decode(resource)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode YAML document %d: %w", document, err)
		}
		if len(resource.Object) > 0 {
			resources = append(resources, resource)
		}
	}
	return resources, nil
}

// Identity formats a human-readable identifier for a Kubernetes resource.
func Identity(resource *unstructured.Unstructured) string {
	return fmt.Sprintf("%s %s/%s %s",
		cmp.Or(resource.GetAPIVersion(), "<unknown-apiVersion>"),
		cmp.Or(resource.GetNamespace(), "<default>"),
		cmp.Or(resource.GetName(), "<unnamed>"),
		cmp.Or(resource.GetKind(), "<unknown-kind>"),
	)
}

// ValidateNamespace checks that metadata.namespace, when present, is a string.
func ValidateNamespace(resource *unstructured.Unstructured) error {
	rawNamespace, _, err := unstructured.NestedFieldNoCopy(resource.Object, "metadata", "namespace")
	if err != nil {
		return fmt.Errorf("read metadata.namespace: %w", err)
	}
	if rawNamespace != nil {
		if _, ok := rawNamespace.(string); !ok {
			return fmt.Errorf("metadata.namespace must be a string, got %T", rawNamespace)
		}
	}
	return nil
}
