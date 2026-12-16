package helmorph

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/chart/common/util"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	"helm.sh/helm/v4/pkg/engine"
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
	cloned := cloneChart(loaded)
	depValues := deepCopyMap(values)
	if depValues == nil {
		depValues = map[string]any{}
	}
	if err := chartutil.ProcessDependencies(cloned, common.Values(depValues)); err != nil {
		return nil, fmt.Errorf("process chart dependencies: %w", err)
	}

	options := common.ReleaseOptions{
		Name:      releaseName,
		Namespace: namespace,
		IsInstall: true,
	}
	renderValues, err := util.ToRenderValues(cloned, values, options, fixedCapabilities())
	if err != nil {
		return nil, fmt.Errorf("validate values and prepare render: %w", err)
	}
	rendered, err := engine.Render(cloned, renderValues)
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

func cloneChart(src *chart.Chart) *chart.Chart {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Metadata != nil {
		md := *src.Metadata
		if src.Metadata.Dependencies != nil {
			md.Dependencies = make([]*chart.Dependency, len(src.Metadata.Dependencies))
			for i, dep := range src.Metadata.Dependencies {
				if dep != nil {
					depCopy := *dep
					md.Dependencies[i] = &depCopy
				}
			}
		}
		cp.Metadata = &md
	}
	cp.Values = deepCopyMap(src.Values)

	deps := src.Dependencies()
	clonedDeps := make([]*chart.Chart, len(deps))
	for i, dep := range deps {
		clonedDeps[i] = cloneChart(dep)
	}
	cp.SetDependencies(clonedDeps...)
	return &cp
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
