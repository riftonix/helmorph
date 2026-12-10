package manifest

import (
	"fmt"
	"maps"
	"strings"

	"github.com/google/go-cmp/cmp"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Verify compares the complete rendered resource set with one input resource.
func Verify(input *unstructured.Unstructured, rendered []*unstructured.Unstructured) error {
	inputIdentity := Identity(input)
	if len(rendered) == 0 {
		return fmt.Errorf("rendered resource set is missing %s", inputIdentity)
	}
	for _, resource := range rendered {
		if identity := Identity(resource); identity != inputIdentity {
			if len(rendered) > 1 {
				return fmt.Errorf("rendered resource set contains unexpected resource %s", identity)
			}
			return fmt.Errorf("rendered resource identity differs: expected %s, got %s", inputIdentity, identity)
		}
	}
	if len(rendered) > 1 {
		return fmt.Errorf("rendered resource set contains unexpected duplicate resource %s", Identity(rendered[1]))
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
