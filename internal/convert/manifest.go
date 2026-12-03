package convert

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// ReadSingleDeployment reads exactly one supported Deployment.
func ReadSingleDeployment(data []byte) (*unstructured.Unstructured, error) {
	resource, err := readDeployment(data)
	if err != nil {
		return nil, err
	}
	if err := validateNativeDeployment(resource); err != nil {
		return nil, err
	}
	return resource, nil
}

func readDeployment(data []byte) (*unstructured.Unstructured, error) {
	resources, err := DecodeResources(data)
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(resources) == 0 {
		return nil, fmt.Errorf("input contains no resources")
	}
	if len(resources) != 1 {
		return nil, fmt.Errorf("input must contain exactly one resource, found %d; second resource is %s", len(resources), resourceIdentity(resources[1]))
	}

	resource := resources[0]
	if resource.GetAPIVersion() != "apps/v1" || resource.GetKind() != "Deployment" {
		return nil, fmt.Errorf("unsupported input %s: expected apps/v1 Deployment", resourceIdentity(resource))
	}
	if resource.GetName() == "" {
		return nil, fmt.Errorf("metadata.name is required")
	}
	return resource, nil
}

func validateNativeDeployment(resource *unstructured.Unstructured) error {
	if _, found, err := unstructured.NestedFieldNoCopy(resource.Object, "spec", "replicas"); err != nil {
		return fmt.Errorf("read spec.replicas: %w", err)
	} else if !found {
		return fmt.Errorf("spec.replicas must be set explicitly")
	}

	containers, found, err := unstructured.NestedSlice(resource.Object, "spec", "template", "spec", "containers")
	if err != nil {
		return fmt.Errorf("read spec.template.spec.containers: %w", err)
	}
	if !found || len(containers) != 1 {
		return fmt.Errorf("spec.template.spec.containers must contain exactly one container")
	}
	container, ok := containers[0].(map[string]any)
	if !ok {
		return fmt.Errorf("spec.template.spec.containers[0] must be an object")
	}
	name, ok := container["name"].(string)
	if !ok || name == "" {
		return fmt.Errorf("spec.template.spec.containers[0].name is required")
	}
	image, ok := container["image"].(string)
	if !ok || image == "" {
		return fmt.Errorf("spec.template.spec.containers[0].image is required")
	}
	if _, _, err := splitImageTag(image); err != nil {
		return fmt.Errorf("spec.template.spec.containers[0].image: %w", err)
	}
	return nil
}

func splitImageTag(image string) (string, string, error) {
	if strings.Contains(image, "@") {
		return "", "", fmt.Errorf("an explicit tag is required, digests are not supported")
	}
	separator := strings.LastIndex(image, ":")
	if separator <= strings.LastIndex(image, "/") || separator == len(image)-1 {
		return "", "", fmt.Errorf("an explicit non-empty tag is required")
	}
	return image[:separator], image[separator+1:], nil
}

func resourceIdentity(resource *unstructured.Unstructured) string {
	namespace := resource.GetNamespace()
	if namespace == "" {
		namespace = "<default>"
	}
	name := resource.GetName()
	if name == "" {
		name = "<unnamed>"
	}
	apiVersion := resource.GetAPIVersion()
	if apiVersion == "" {
		apiVersion = "<unknown-apiVersion>"
	}
	kind := resource.GetKind()
	if kind == "" {
		kind = "<unknown-kind>"
	}
	return fmt.Sprintf("%s %s/%s %s", apiVersion, namespace, name, kind)
}

// Convert generates values and returns them only after render verification.
func Convert(chartSource string, manifest []byte, releaseName string) ([]byte, error) {
	loaded, err := LoadChart(chartSource)
	if err != nil {
		return nil, err
	}
	input, err := ReadSingleDeployment(manifest)
	if err != nil {
		return nil, err
	}
	values, err := nativeValues(input)
	if err != nil {
		return nil, fmt.Errorf("convert Deployment: %w", err)
	}
	valuesYAML, err := marshalValues(values)
	if err != nil {
		return nil, err
	}
	if err := renderAndVerify(loaded, valuesYAML, input, releaseName); err != nil {
		return nil, err
	}
	return valuesYAML, nil
}

func marshalValues(values map[string]any) ([]byte, error) {
	output, err := yaml.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("serialize values: %w", err)
	}
	return output, nil
}
