package optimizer

import (
	"maps"
	"slices"
	"strings"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// AdoptCandidate describes one chart-specific candidate overlay produced by a
// Candidates callback to adopt a single base-rendered resource.
type AdoptCandidate struct {
	Overlay    map[string]any
	Section    string
	Subchart   string
	Collection string
	Key        string
	TopSection string
}

// AdoptRequest provides the current optimization state to a chart-specific
// candidate generator for one base-matching target resource.
type AdoptRequest struct {
	Base                map[string]any
	CurrentOverlay      map[string]any
	TargetKey           manifest.ResourceKey
	RemoveExtraKey      string
	AdoptedKeys         map[string]map[string]bool
	AdoptedSubchartKeys map[string]map[string]map[string]bool
	AdoptedTopSections  map[string]bool
}

// AdoptCandidatesFunc generates candidate overlays for adopting one resource
// from the base layer without coupling internal/optimizer to chart conventions.
type AdoptCandidatesFunc func(req AdoptRequest) ([]AdoptCandidate, error)

// AdoptBasePass adopts target resources that are already reproduced identically
// by ctx.Base directly from the base layer, removing their baseline extraDeploy
// copies and corresponding base disablements transactionally.
type AdoptBasePass struct {
	Candidates AdoptCandidatesFunc
}

// Name returns the stable pass name.
func (AdoptBasePass) Name() string {
	return "adopt-base"
}

// Apply returns a copy of state with base-reproduced target resources adopted.
func (p AdoptBasePass) Apply(ctx Context, state State) (State, error) {
	if len(ctx.Base) == 0 || len(state.ExtraDeploy) == 0 || ctx.Verify == nil {
		return state, nil
	}

	// Fast path: base alone reproduces the complete target set.
	if ctx.Verify(ctx.Base) {
		return State{
			Overlay: map[string]any{},
		}, nil
	}

	if ctx.RenderResources == nil || len(ctx.Targets) == 0 || p.Candidates == nil {
		return state, nil
	}

	baseRendered, err := ctx.RenderResources(ctx.Base)
	if err != nil || len(baseRendered) == 0 {
		return state, nil
	}

	baseByKey := make(map[manifest.ResourceKey]*unstructured.Unstructured, len(baseRendered))
	dupKeys := map[manifest.ResourceKey]bool{}
	for _, res := range baseRendered {
		if res == nil {
			continue
		}
		key := manifest.KeyOf(res)
		if _, exists := baseByKey[key]; exists {
			dupKeys[key] = true
			continue
		}
		baseByKey[key] = res
	}

	var matching []manifest.ResourceKey
	for key := range state.ExtraDeploy {
		if dupKeys[key] {
			continue
		}
		target := ctx.Targets[key]
		baseRes, ok := baseByKey[key]
		if target == nil || !ok {
			continue
		}
		if gocmp.Equal(target.Object, baseRes.Object) {
			matching = append(matching, key)
		}
	}
	if len(matching) == 0 {
		return state, nil
	}
	slices.SortFunc(matching, compareResourceKeys)

	copyFn := ctx.Copy
	if copyFn == nil {
		copyFn = deepCopyMap
	}

	out := State{
		Overlay:             copyFn(state.Overlay),
		ExtraDeploy:         maps.Clone(state.ExtraDeploy),
		AdoptedKeys:         cloneNestedBoolMap(state.AdoptedKeys),
		AdoptedSubchartKeys: cloneSubchartBoolMap(state.AdoptedSubchartKeys),
		AdoptedTopSections:  maps.Clone(state.AdoptedTopSections),
	}
	if out.Overlay == nil {
		out.Overlay = map[string]any{}
	}

	for _, key := range matching {
		eKey, stillInExtra := out.ExtraDeploy[key]
		if !stillInExtra {
			continue
		}
		cands, err := p.Candidates(AdoptRequest{
			Base:                ctx.Base,
			CurrentOverlay:      out.Overlay,
			TargetKey:           key,
			RemoveExtraKey:      eKey,
			AdoptedKeys:         out.AdoptedKeys,
			AdoptedSubchartKeys: out.AdoptedSubchartKeys,
			AdoptedTopSections:  out.AdoptedTopSections,
		})
		if err != nil {
			return State{}, err
		}
		for _, cand := range cands {
			if ctx.Verify(ctx.Merge(ctx.Base, cand.Overlay)) {
				out.Overlay = copyFn(cand.Overlay)
				delete(out.ExtraDeploy, key)
				recordAdopted(&out, cand)
				break
			}
		}
	}

	return out, nil
}

func recordAdopted(state *State, cand AdoptCandidate) {
	switch {
	case cand.Section != "" && cand.Key != "":
		if state.AdoptedKeys == nil {
			state.AdoptedKeys = map[string]map[string]bool{}
		}
		if state.AdoptedKeys[cand.Section] == nil {
			state.AdoptedKeys[cand.Section] = map[string]bool{}
		}
		state.AdoptedKeys[cand.Section][cand.Key] = true
	case cand.Subchart != "" && cand.Collection != "" && cand.Key != "":
		if state.AdoptedSubchartKeys == nil {
			state.AdoptedSubchartKeys = map[string]map[string]map[string]bool{}
		}
		if state.AdoptedSubchartKeys[cand.Subchart] == nil {
			state.AdoptedSubchartKeys[cand.Subchart] = map[string]map[string]bool{}
		}
		if state.AdoptedSubchartKeys[cand.Subchart][cand.Collection] == nil {
			state.AdoptedSubchartKeys[cand.Subchart][cand.Collection] = map[string]bool{}
		}
		state.AdoptedSubchartKeys[cand.Subchart][cand.Collection][cand.Key] = true
	case cand.TopSection != "":
		if state.AdoptedTopSections == nil {
			state.AdoptedTopSections = map[string]bool{}
		}
		state.AdoptedTopSections[cand.TopSection] = true
	}
}

func cloneNestedBoolMap(src map[string]map[string]bool) map[string]map[string]bool {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]bool, len(src))
	for k, v := range src {
		out[k] = maps.Clone(v)
	}
	return out
}

func cloneSubchartBoolMap(src map[string]map[string]map[string]bool) map[string]map[string]map[string]bool {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]map[string]bool, len(src))
	for sub, cols := range src {
		out[sub] = cloneNestedBoolMap(cols)
	}
	return out
}

func compareResourceKeys(a, b manifest.ResourceKey) int {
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
