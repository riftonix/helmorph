package convert

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

const fixedKubeVersion = "v1.31.0"

// Render validates values and renders the chart with fixed Kubernetes capabilities.
func Render(loaded *chart.Chart, valuesYAML []byte, releaseName, namespace string) ([]byte, error) {
	values := map[string]any{}
	if err := yaml.Unmarshal(valuesYAML, &values); err != nil {
		return nil, fmt.Errorf("parse values: %w", err)
	}

	options := chartutil.ReleaseOptions{
		Name:      releaseName,
		Namespace: namespace,
		IsInstall: true,
	}
	renderValues, err := chartutil.ToRenderValues(loaded, values, options, fixedCapabilities())
	if err != nil {
		return nil, fmt.Errorf("validate values and prepare render: %w", err)
	}

	rendered, err := engine.Render(loaded, renderValues)
	if err != nil {
		return nil, fmt.Errorf("render chart: %w", err)
	}

	paths := make([]string, 0, len(rendered))
	for path := range rendered {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	var output bytes.Buffer
	for _, path := range paths {
		if strings.HasSuffix(path, "/templates/NOTES.txt") || strings.HasSuffix(path, "/templates/_compat.tpl") {
			continue
		}
		content := strings.TrimSpace(rendered[path])
		if content == "" {
			continue
		}
		output.WriteString("---\n")
		output.WriteString(content)
		output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

func fixedCapabilities() *chartutil.Capabilities {
	capabilities := chartutil.DefaultCapabilities.Copy()
	capabilities.KubeVersion = chartutil.KubeVersion{
		Version: fixedKubeVersion,
		Major:   "1",
		Minor:   "31",
	}
	return capabilities
}

// DecodeResources reads all non-empty YAML documents as unstructured resources.
func DecodeResources(data []byte) ([]*unstructured.Unstructured, error) {
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	var resources []*unstructured.Unstructured
	for document := 1; ; document++ {
		resource := &unstructured.Unstructured{}
		err := decoder.Decode(resource)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode YAML document %d: %w", document, err)
		}
		if len(resource.Object) == 0 {
			continue
		}
		resources = append(resources, resource)
	}
	return resources, nil
}
