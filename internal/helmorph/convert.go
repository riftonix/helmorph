package helmorph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/riftonix/helmorph/internal/mapping"
	"github.com/riftonix/helmorph/internal/ocichart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// ReadSingleDeployment reads and validates one apps/v1 Deployment with metadata.name.
func ReadSingleDeployment(data []byte) (*unstructured.Unstructured, error) {
	parsed, err := ParseInput(data)
	if err != nil {
		return nil, err
	}
	return selectSingleDeployment(parsed.Resources)
}

func selectSingleDeployment(resources []*unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if len(resources) == 0 {
		return nil, errors.New("input contains no resources")
	}
	if len(resources) != 1 {
		return nil, fmt.Errorf("input must contain exactly one resource, found %d; second resource is %s", len(resources), resourceIdentity(resources[1]))
	}
	resource := resources[0]
	if resource.GetAPIVersion() != "apps/v1" || resource.GetKind() != "Deployment" {
		return nil, fmt.Errorf("unsupported input %s: expected apps/v1 Deployment", resourceIdentity(resource))
	}
	if resource.GetName() == "" {
		return nil, errors.New("metadata.name is required")
	}
	return resource, nil
}

func resourceIdentity(resource *unstructured.Unstructured) string {
	return fmt.Sprintf("%s %s/%s %s",
		cmp.Or(resource.GetAPIVersion(), "<unknown-apiVersion>"),
		cmp.Or(resource.GetNamespace(), "<default>"),
		cmp.Or(resource.GetName(), "<unnamed>"),
		cmp.Or(resource.GetKind(), "<unknown-kind>"),
	)
}

// ConvertOptions configures native Deployment conversion.
type ConvertOptions struct {
	Source      ocichart.Source
	Manifest    []byte
	ReleaseName string
	Namespace   string
	BaseValues  [][]byte
	Strict      bool
	Diagnostics io.Writer
}

// Convert generates native Helm overlay values and returns them only after render verification.
func Convert(ctx context.Context, loader *ocichart.Loader, opts ConvertOptions) ([]byte, error) {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return nil, err
	}
	parsed, err := ParseInput(opts.Manifest)
	if err != nil {
		return nil, err
	}
	releaseName, inferred, err := ResolveReleaseName(opts.ReleaseName, parsed)
	if err != nil {
		return nil, err
	}
	if inferred && opts.Diagnostics != nil {
		fmt.Fprintf(opts.Diagnostics, "helmorph: inferred --release-name=%s\n", releaseName)
	}
	renderNamespace, err := ResolveRenderNamespace(opts.Namespace, parsed)
	if err != nil {
		return nil, err
	}
	input, err := selectSingleDeployment(parsed.Resources)
	if err != nil {
		return nil, err
	}
	baseLayers, err := parseBaseValues(opts.BaseValues)
	if err != nil {
		return nil, err
	}
	mergedBase := mergeValueMaps(baseLayers...)
	overlay, err := mapping.MapDeployment(input, releaseName, mergedBase)
	if err != nil {
		return nil, fmt.Errorf("convert Deployment: %w", err)
	}
	if err := renderAndVerify(loaded, mergeValueMaps(mergedBase, overlay), input, releaseName, renderNamespace); err != nil {
		return nil, err
	}
	if len(opts.BaseValues) > 0 {
		overlay = pruneOverlay(loaded, mergedBase, overlay, input, releaseName, renderNamespace)
		if err := renderAndVerify(loaded, mergeValueMaps(mergedBase, overlay), input, releaseName, renderNamespace); err != nil {
			return nil, err
		}
	}
	output, err := yaml.Marshal(overlay)
	if err != nil {
		return nil, fmt.Errorf("serialize values: %w", err)
	}
	return output, nil
}
