package optimizer

import (
	"fmt"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Fallback records a target resource kept in extraDeploy along with the reason
// it could not be represented natively.
type Fallback struct {
	Key      manifest.ResourceKey
	Identity string
	Section  string
	EntryKey string
	Reason   string
}

// State carries the verified overlay values and per-resource optimization
// tracking across optimization passes.
type State struct {
	Overlay             map[string]any
	ExtraDeploy         map[manifest.ResourceKey]string
	Fallbacks           []Fallback
	AdoptedKeys         map[string]map[string]bool
	AdoptedSubchartKeys map[string]map[string]map[string]bool
	AdoptedTopSections  map[string]bool
}

// Context supplies the read-only merged base layer and Helm-agnostic
// operations required by verified optimization passes.
type Context struct {
	Base            map[string]any
	Targets         map[manifest.ResourceKey]*unstructured.Unstructured
	Copy            func(map[string]any) map[string]any
	Merge           func(...map[string]any) map[string]any
	Render          func(map[string]any) ([]byte, error)
	RenderResources func(map[string]any) ([]*unstructured.Unstructured, error)
	Verify          func(map[string]any) bool
	VerifyReport    func(map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error)
}

// Pass is a named semantics-preserving transformation over a verified overlay.
type Pass interface {
	Name() string
	Apply(ctx Context, state State) (State, error)
}

// Run executes passes sequentially, threading State from each pass to the next.
func Run(ctx Context, initial State, passes ...Pass) (State, error) {
	state := initial
	for _, pass := range passes {
		if pass == nil {
			continue
		}
		next, err := pass.Apply(ctx, state)
		if err != nil {
			return State{}, fmt.Errorf("optimizer pass %s: %w", pass.Name(), err)
		}
		state = next
	}
	return state, nil
}
