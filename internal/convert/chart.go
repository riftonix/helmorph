package convert

import (
	"fmt"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
)

const (
	supportedChartName    = "nxs-universal-chart"
	supportedChartVersion = "3.2.0"
)

// LoadChart loads a local chart archive and rejects unsupported chart identities.
func LoadChart(path string) (*chart.Chart, error) {
	loaded, err := loader.LoadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load chart %q: %w", path, err)
	}
	if loaded.Metadata == nil {
		return nil, fmt.Errorf("chart %q has no metadata", path)
	}
	if loaded.Metadata.Name != supportedChartName {
		return nil, fmt.Errorf("unsupported chart name %q, expected %q", loaded.Metadata.Name, supportedChartName)
	}
	if loaded.Metadata.Version != supportedChartVersion {
		return nil, fmt.Errorf("unsupported chart version %q, expected %q", loaded.Metadata.Version, supportedChartVersion)
	}
	return loaded, nil
}
