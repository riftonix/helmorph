package manifest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	gocmp "github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// ResourceKey uniquely identifies a normalized Kubernetes resource within a set.
type ResourceKey struct {
	APIVersion string
	Kind       string
	Namespace  string
	Name       string
}

// KeyOf returns the ResourceKey of a Kubernetes resource.
func KeyOf(resource *unstructured.Unstructured) ResourceKey {
	if resource == nil {
		return ResourceKey{}
	}
	return ResourceKey{
		APIVersion: resource.GetAPIVersion(),
		Kind:       resource.GetKind(),
		Namespace:  resource.GetNamespace(),
		Name:       resource.GetName(),
	}
}

// FormatIdentity returns a human-readable resource identity using renderNamespace
// for release-scoped namespaced resources.
func FormatIdentity(key ResourceKey, renderNamespace string) string {
	apiVersion := cmp.Or(key.APIVersion, "<unknown-apiVersion>")
	name := cmp.Or(key.Name, "<unnamed>")
	kind := cmp.Or(key.Kind, "<unknown-kind>")
	if IsClusterScoped(key.Kind) && key.Namespace == "" {
		return fmt.Sprintf("%s %s %s", apiVersion, name, kind)
	}
	ns := cmp.Or(key.Namespace, renderNamespace, metav1.NamespaceDefault)
	return fmt.Sprintf("%s %s/%s %s", apiVersion, ns, name, kind)
}

// MismatchKind categorizes a resource-set verification discrepancy.
type MismatchKind string

const (
	MismatchMissing    MismatchKind = "missing"
	MismatchUnexpected MismatchKind = "unexpected"
	MismatchDuplicate  MismatchKind = "duplicate"
	MismatchDiff       MismatchKind = "diff"
)

// ResourceMismatch describes one discrepancy between expected and rendered resource sets.
type ResourceMismatch struct {
	Key       ResourceKey
	Identity  string
	Kind      MismatchKind
	FieldPath string
	Reason    string
}

// String formats the mismatch as a human-readable diagnostic.
func (m ResourceMismatch) String() string {
	switch m.Kind {
	case MismatchMissing:
		return fmt.Sprintf("rendered resource set is missing %s", m.Identity)
	case MismatchUnexpected:
		return fmt.Sprintf("rendered resource set contains unexpected resource %s", m.Identity)
	case MismatchDuplicate:
		return fmt.Sprintf("rendered resource set contains unexpected duplicate resource %s", m.Identity)
	case MismatchDiff:
		if m.Reason == "" {
			return fmt.Sprintf("resource %s differs", m.Identity)
		}
		return fmt.Sprintf("resource %s differs at %s", m.Identity, m.Reason)
	default:
		return fmt.Sprintf("resource %s: %s", m.Identity, m.Reason)
	}
}

// VerifyReport holds all structured mismatches found by VerifySet.
type VerifyReport struct {
	Mismatches []ResourceMismatch
}

// OK reports whether the rendered resource set matched the expected set.
func (r *VerifyReport) OK() bool {
	return r == nil || len(r.Mismatches) == 0
}

// Err formats the report as an error, or returns nil when OK.
func (r *VerifyReport) Err() error {
	if r.OK() {
		return nil
	}
	if len(r.Mismatches) == 1 {
		return fmt.Errorf("%s", r.Mismatches[0].String())
	}
	parts := make([]string, len(r.Mismatches))
	for i, m := range r.Mismatches {
		parts[i] = m.String()
	}
	return fmt.Errorf("%s", strings.Join(parts, "; "))
}

// VerifySet normalizes inputs and rendered resources using renderNamespace and
// compares the full resource sets by canonical identity.
func VerifySet(inputs, rendered []*unstructured.Unstructured, renderNamespace string) *VerifyReport {
	if renderNamespace == "" {
		renderNamespace = metav1.NamespaceDefault
	}
	report := &VerifyReport{}

	expectedMap := make(map[ResourceKey]*unstructured.Unstructured, len(inputs))
	expectedKeys := make([]ResourceKey, 0, len(inputs))
	for _, raw := range inputs {
		norm := NormalizeResource(raw, renderNamespace)
		key := KeyOf(norm)
		if _, dup := expectedMap[key]; dup {
			report.Mismatches = append(report.Mismatches, ResourceMismatch{
				Key:      key,
				Identity: FormatIdentity(key, renderNamespace),
				Kind:     MismatchDuplicate,
				Reason:   "duplicate resource in input",
			})
			continue
		}
		expectedMap[key] = norm
		expectedKeys = append(expectedKeys, key)
	}
	slices.SortFunc(expectedKeys, compareResourceKeys)

	renderedMap := make(map[ResourceKey]*unstructured.Unstructured, len(rendered))
	renderedKeys := make([]ResourceKey, 0, len(rendered))
	for _, raw := range rendered {
		norm := NormalizeResource(raw, renderNamespace)
		key := KeyOf(norm)
		if _, dup := renderedMap[key]; dup {
			report.Mismatches = append(report.Mismatches, ResourceMismatch{
				Key:      key,
				Identity: FormatIdentity(key, renderNamespace),
				Kind:     MismatchDuplicate,
			})
			continue
		}
		renderedMap[key] = norm
		renderedKeys = append(renderedKeys, key)
	}
	slices.SortFunc(renderedKeys, compareResourceKeys)

	// Check every expected resource for missing or field-level differences.
	for _, key := range expectedKeys {
		expected := expectedMap[key]
		actual, ok := renderedMap[key]
		if !ok {
			report.Mismatches = append(report.Mismatches, ResourceMismatch{
				Key:      key,
				Identity: FormatIdentity(key, renderNamespace),
				Kind:     MismatchMissing,
			})
			continue
		}
		var reporter diffReporter
		if !gocmp.Equal(expected.Object, actual.Object, gocmp.Reporter(&reporter)) {
			report.Mismatches = append(report.Mismatches, ResourceMismatch{
				Key:       key,
				Identity:  FormatIdentity(key, renderNamespace),
				Kind:      MismatchDiff,
				FieldPath: reporter.fieldPath,
				Reason:    reporter.reason,
			})
		}
	}

	// Check for unexpected rendered resources not present in inputs.
	for _, key := range renderedKeys {
		if _, ok := expectedMap[key]; !ok {
			report.Mismatches = append(report.Mismatches, ResourceMismatch{
				Key:      key,
				Identity: FormatIdentity(key, renderNamespace),
				Kind:     MismatchUnexpected,
			})
		}
	}

	return report
}

func compareResourceKeys(a, b ResourceKey) int {
	if c := strings.Compare(a.APIVersion, b.APIVersion); c != 0 {
		return c
	}
	if c := strings.Compare(a.Kind, b.Kind); c != 0 {
		return c
	}
	if c := strings.Compare(a.Namespace, b.Namespace); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

type diffReporter struct {
	path      gocmp.Path
	fieldPath string
	reason    string
}

func (r *diffReporter) PushStep(ps gocmp.PathStep) { r.path = append(r.path, ps) }
func (r *diffReporter) PopStep()                   { r.path = r.path[:len(r.path)-1] }

func (r *diffReporter) Report(rs gocmp.Result) {
	if rs.Equal() || r.reason != "" {
		return
	}
	var b strings.Builder
	for _, step := range r.path {
		switch s := step.(type) {
		case gocmp.MapIndex:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			fmt.Fprint(&b, s.Key().Interface())
		case gocmp.SliceIndex:
			ix, iy := s.SplitKeys()
			if ix < 0 {
				ix = iy
			}
			fmt.Fprintf(&b, "[%d]", ix)
		}
	}
	r.fieldPath = b.String()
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
