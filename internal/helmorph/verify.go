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

// VerifyOptions configures Helm values verification against a reference Deployment.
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
// and compares the full output with the reference Deployment.
func VerifyValues(ctx context.Context, loader *ocichart.Loader, opts VerifyOptions) error {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return err
	}
	parsed, err := input.Parse(opts.Reference)
	if err != nil {
		return fmt.Errorf("reference Deployment: %w", err)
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
	reference, err := selectSingleDeployment(parsed.Resources)
	if err != nil {
		return fmt.Errorf("reference Deployment: %w", err)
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
	return renderAndVerify(loaded, merged, reference, releaseName, renderNamespace)
}

func renderAndVerify(loaded *chart.Chart, values map[string]any, reference *unstructured.Unstructured, releaseName, renderNamespace string) error {
	if err := manifest.ValidateNamespace(reference); err != nil {
		return err
	}
	namespace := renderNamespace
	if namespace == "" {
		namespace = reference.GetNamespace()
	}
	if namespace == "" {
		namespace = metav1.NamespaceDefault
	}
	if reference.GetNamespace() == "" {
		reference = reference.DeepCopy()
		reference.SetNamespace(namespace)
	}

	renderedYAML, err := renderMap(loaded, values, releaseName, namespace)
	if err != nil {
		return err
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		return fmt.Errorf("read rendered resources: %w", err)
	}
	return manifest.Verify(reference, rendered)
}
