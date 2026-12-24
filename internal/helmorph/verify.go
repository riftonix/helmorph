package helmorph

import (
	"context"
	"fmt"
	"io"

	"github.com/riftonix/helmorph/internal/input"
	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/ocichart"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// VerifyOptions configures Helm values verification against a reference resource set.
type VerifyOptions struct {
	Source      ocichart.Source
	Values      []byte
	Reference   []byte
	ReleaseName string
	Namespace   string
	BaseValues  [][]byte
	Diagnostics io.Writer
}

// VerifyValues merges any base layers beneath the supplied values, renders the result,
// and compares the full normalized rendered resource set against the reference manifests.
func VerifyValues(ctx context.Context, loader *ocichart.Loader, opts VerifyOptions) error {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return err
	}
	parsed, err := input.Parse(opts.Reference)
	if err != nil {
		return fmt.Errorf("reference manifests: %w", err)
	}
	releaseName, inferred, err := input.ResolveReleaseName(opts.ReleaseName, parsed)
	if err != nil {
		return err
	}
	if inferred && opts.Diagnostics != nil {
		fmt.Fprintf(opts.Diagnostics, "helmorph: inferred --release-name=%s\n", releaseName)
	}
	renderNamespace, err := input.ResolveRenderNamespace(opts.Namespace, parsed)
	if err != nil {
		return err
	}
	baseLayers, err := parseBaseValues(opts.BaseValues)
	if err != nil {
		return err
	}
	valuesLayer, err := parseValuesYAML(opts.Values)
	if err != nil {
		return fmt.Errorf("parse values: %w", err)
	}
	merged := mergeValueMaps(append(baseLayers, valuesLayer)...)
	report, err := renderAndVerifySet(loaded, merged, parsed.Resources, releaseName, renderNamespace)
	if err != nil {
		return err
	}
	return report.Err()
}

func renderAndVerifySet(loaded *chart.Chart, values map[string]any, references []*unstructured.Unstructured, releaseName, renderNamespace string) (*manifest.VerifyReport, error) {
	report, _, err := renderAndVerifySetWithResources(loaded, values, references, releaseName, renderNamespace)
	return report, err
}

func renderAndVerifySetWithResources(loaded *chart.Chart, values map[string]any, references []*unstructured.Unstructured, releaseName, renderNamespace string) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
	namespace := renderNamespace
	if namespace == "" {
		namespace = metav1.NamespaceDefault
	}
	renderedYAML, err := renderMap(loaded, values, releaseName, namespace)
	if err != nil {
		return nil, nil, err
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		return nil, nil, fmt.Errorf("read rendered resources: %w", err)
	}
	normalized := make([]*unstructured.Unstructured, 0, len(rendered))
	for _, r := range rendered {
		if r == nil {
			continue
		}
		normalized = append(normalized, manifest.NormalizeResource(r, namespace))
	}
	return manifest.VerifySet(references, normalized, namespace), normalized, nil
}
