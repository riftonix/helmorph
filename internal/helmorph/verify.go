package helmorph

import (
	"context"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/google/go-cmp/cmp"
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
// and strictly compares the full output with the reference Deployment.
func VerifyValues(ctx context.Context, loader *ocichart.Loader, opts VerifyOptions) error {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return err
	}
	parsed, err := ParseInput(opts.Reference)
	if err != nil {
		return fmt.Errorf("reference Deployment: %w", err)
	}
	releaseName, inferred, err := ResolveReleaseName(opts.ReleaseName, parsed)
	if err != nil {
		return err
	}
	if inferred && opts.Diagnostics != nil {
		fmt.Fprintf(opts.Diagnostics, "helmorph: inferred --release-name=%s\n", releaseName)
	}
	renderNamespace, err := ResolveRenderNamespace(opts.Namespace, parsed)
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
	if err := validateNamespaceField(reference); err != nil {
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
	rendered, err := DecodeResources(renderedYAML)
	if err != nil {
		return fmt.Errorf("read rendered resources: %w", err)
	}
	return Verify(reference, rendered)
}

// Verify compares the complete rendered resource set with one input Deployment.
func Verify(input *unstructured.Unstructured, rendered []*unstructured.Unstructured) error {
	inputIdentity := resourceIdentity(input)
	if len(rendered) == 0 {
		return fmt.Errorf("rendered resource set is missing %s", inputIdentity)
	}
	for _, resource := range rendered {
		if identity := resourceIdentity(resource); identity != inputIdentity {
			if len(rendered) > 1 {
				return fmt.Errorf("rendered resource set contains unexpected resource %s", identity)
			}
			return fmt.Errorf("rendered resource identity differs: expected %s, got %s", inputIdentity, identity)
		}
	}
	if len(rendered) > 1 {
		return fmt.Errorf("rendered resource set contains unexpected duplicate resource %s", resourceIdentity(rendered[1]))
	}

	expectedObject := maps.Clone(input.Object)
	actualObject := maps.Clone(rendered[0].Object)
	delete(expectedObject, "status")
	delete(actualObject, "status")

	var reporter diffReporter
	if cmp.Equal(expectedObject, actualObject, cmp.Reporter(&reporter)) {
		return nil
	}
	if reporter.reason == "" {
		return fmt.Errorf("resource %s differs", inputIdentity)
	}
	return fmt.Errorf("resource %s differs at %s", inputIdentity, reporter.reason)
}

type diffReporter struct {
	path   cmp.Path
	reason string
}

func (r *diffReporter) PushStep(ps cmp.PathStep) { r.path = append(r.path, ps) }
func (r *diffReporter) PopStep()                 { r.path = r.path[:len(r.path)-1] }

func (r *diffReporter) Report(rs cmp.Result) {
	if rs.Equal() || r.reason != "" {
		return
	}
	var b strings.Builder
	for _, step := range r.path {
		switch s := step.(type) {
		case cmp.MapIndex:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			fmt.Fprint(&b, s.Key().Interface())
		case cmp.SliceIndex:
			ix, iy := s.SplitKeys()
			if ix < 0 {
				ix = iy
			}
			fmt.Fprintf(&b, "[%d]", ix)
		}
	}
	vx, vy := r.path.Last().Values()
	var detail string
	switch {
	case !vx.IsValid():
		detail = "field is missing from input"
	case !vy.IsValid():
		detail = "field is missing from rendered resource"
	default:
		detail = fmt.Sprintf("expected %v, got %v", vx.Interface(), vy.Interface())
	}
	if b.Len() == 0 {
		r.reason = detail
		return
	}
	r.reason = fmt.Sprintf("%s: %s", b.String(), detail)
}
