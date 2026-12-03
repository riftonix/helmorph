package convert

import (
	"fmt"
	"reflect"
	"sort"

	"helm.sh/helm/v3/pkg/chart"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// VerifyValues renders supplied values and compares the full result with the reference Deployment.
func VerifyValues(chartSource string, valuesYAML, referenceYAML []byte, releaseName string) error {
	loaded, err := LoadChart(chartSource)
	if err != nil {
		return err
	}
	reference, err := readDeployment(referenceYAML)
	if err != nil {
		return fmt.Errorf("reference Deployment: %w", err)
	}
	return renderAndVerify(loaded, valuesYAML, reference, releaseName)
}

func renderAndVerify(loaded *chart.Chart, valuesYAML []byte, reference *unstructured.Unstructured, releaseName string) error {
	rawNamespace, _, err := unstructured.NestedFieldNoCopy(reference.Object, "metadata", "namespace")
	if err != nil {
		return fmt.Errorf("read metadata.namespace: %w", err)
	}
	namespace, isString := rawNamespace.(string)
	if rawNamespace != nil && !isString {
		return fmt.Errorf("metadata.namespace must be a string, got %T", rawNamespace)
	}
	if namespace == "" {
		namespace = metav1.NamespaceDefault
		reference = reference.DeepCopy()
		reference.SetNamespace(namespace)
	}

	renderedYAML, err := Render(loaded, valuesYAML, releaseName, namespace)
	if err != nil {
		return err
	}
	rendered, err := DecodeResources(renderedYAML)
	if err != nil {
		return fmt.Errorf("read rendered resources: %w", err)
	}
	return Verify(reference, rendered)
}

// Verify compares the complete rendered resource set with one input Deployment.
func Verify(input *unstructured.Unstructured, rendered []*unstructured.Unstructured) error {
	if len(rendered) == 0 {
		return fmt.Errorf("rendered resource set is missing %s", resourceIdentity(input))
	}

	inputIdentity := resourceIdentity(input)
	for _, resource := range rendered {
		if resourceIdentity(resource) != inputIdentity {
			if len(rendered) > 1 {
				return fmt.Errorf("rendered resource set contains unexpected resource %s", resourceIdentity(resource))
			}
			return fmt.Errorf("rendered resource identity differs: expected %s, got %s", inputIdentity, resourceIdentity(resource))
		}
	}
	if len(rendered) > 1 {
		return fmt.Errorf("rendered resource set contains unexpected duplicate resource %s", resourceIdentity(rendered[1]))
	}

	expectedObject := input.DeepCopy().Object
	actualObject := rendered[0].DeepCopy().Object
	delete(expectedObject, "status")
	delete(actualObject, "status")
	if reflect.DeepEqual(expectedObject, actualObject) {
		return nil
	}

	difference := firstDifference(expectedObject, actualObject, "")
	if difference == nil {
		return fmt.Errorf("resource %s differs", inputIdentity)
	}
	return fmt.Errorf("resource %s differs at %s: %s", inputIdentity, difference.path, difference.reason)
}

type fieldDifference struct {
	path   string
	reason string
}

func firstDifference(expected, actual any, path string) *fieldDifference {
	expectedMap, expectedIsMap := expected.(map[string]any)
	actualMap, actualIsMap := actual.(map[string]any)
	if expectedIsMap || actualIsMap {
		if !expectedIsMap || !actualIsMap {
			return &fieldDifference{path: path, reason: fmt.Sprintf("expected %T, got %T", expected, actual)}
		}
		keys := make([]string, 0, len(expectedMap)+len(actualMap))
		seen := make(map[string]struct{}, len(expectedMap)+len(actualMap))
		for key := range expectedMap {
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
		for key := range actualMap {
			if _, found := seen[key]; !found {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			fieldPath := key
			if path != "" {
				fieldPath = path + "." + key
			}
			expectedValue, expectedFound := expectedMap[key]
			actualValue, actualFound := actualMap[key]
			if !expectedFound {
				return &fieldDifference{path: fieldPath, reason: "field is missing from input"}
			}
			if !actualFound {
				return &fieldDifference{path: fieldPath, reason: "field is missing from rendered resource"}
			}
			if difference := firstDifference(expectedValue, actualValue, fieldPath); difference != nil {
				return difference
			}
		}
		return nil
	}

	expectedList, expectedIsList := expected.([]any)
	actualList, actualIsList := actual.([]any)
	if expectedIsList || actualIsList {
		if !expectedIsList || !actualIsList {
			return &fieldDifference{path: path, reason: fmt.Sprintf("expected %T, got %T", expected, actual)}
		}
		if len(expectedList) != len(actualList) {
			return &fieldDifference{path: path, reason: fmt.Sprintf("list length differs: expected %d, got %d", len(expectedList), len(actualList))}
		}
		for index := range expectedList {
			itemPath := fmt.Sprintf("%s[%d]", path, index)
			if difference := firstDifference(expectedList[index], actualList[index], itemPath); difference != nil {
				return difference
			}
		}
		return nil
	}

	if !reflect.DeepEqual(expected, actual) {
		return &fieldDifference{path: path, reason: fmt.Sprintf("expected %v, got %v", expected, actual)}
	}
	return nil
}
