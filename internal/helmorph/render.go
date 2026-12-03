package helmorph

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/chart/common/util"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/engine"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

const fixedKubeVersion = "v1.31.0"

// Render validates valuesYAML and renders the chart with fixed Kubernetes capabilities.
func Render(loaded *chart.Chart, valuesYAML []byte, releaseName, namespace string) ([]byte, error) {
	values := map[string]any{}
	if err := yaml.Unmarshal(valuesYAML, &values); err != nil {
		return nil, fmt.Errorf("parse values: %w", err)
	}
	return renderMap(loaded, values, releaseName, namespace)
}

func renderMap(loaded *chart.Chart, values map[string]any, releaseName, namespace string) ([]byte, error) {
	options := common.ReleaseOptions{
		Name:      releaseName,
		Namespace: namespace,
		IsInstall: true,
	}
	renderValues, err := util.ToRenderValues(loaded, values, options, fixedCapabilities())
	if err != nil {
		return nil, fmt.Errorf("validate values and prepare render: %w", err)
	}
	rendered, err := engine.Render(loaded, renderValues)
	if err != nil {
		return nil, fmt.Errorf("render chart: %w", err)
	}

	var output bytes.Buffer
	for _, path := range slices.Sorted(maps.Keys(rendered)) {
		if strings.HasSuffix(path, "/templates/NOTES.txt") || strings.HasSuffix(path, "/templates/_compat.tpl") {
			continue
		}
		if content := strings.TrimSpace(rendered[path]); content != "" {
			output.WriteString("---\n")
			output.WriteString(content)
			output.WriteByte('\n')
		}
	}
	return output.Bytes(), nil
}

func fixedCapabilities() *common.Capabilities {
	capabilities := common.DefaultCapabilities.Copy()
	capabilities.KubeVersion = common.KubeVersion{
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
