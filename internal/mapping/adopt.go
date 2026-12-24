package mapping

import (
	"fmt"
	"maps"
	"strings"

	"cuelang.org/go/cue"
)

// AdoptCandidate describes one CUE-computed candidate overlay that adopts a
// single base-rendered resource and drops its baseline extraDeploy copy.
type AdoptCandidate struct {
	Overlay    map[string]any
	Section    string
	Subchart   string
	Collection string
	Key        string
	TopSection string
}

// AdoptCandidatesOptions configures CUE-backed adoption candidate generation.
type AdoptCandidatesOptions struct {
	Base                map[string]any
	CurrentOverlay      map[string]any
	TargetKind          string
	TargetName          string
	RemoveExtraKey      string
	AdoptedKeys         map[string]map[string]bool
	AdoptedSubchartKeys map[string]map[string]map[string]bool
	AdoptedTopSections  map[string]bool
}

type adoptRef struct {
	Section    string `json:"section"`
	Subchart   string `json:"subchart"`
	Collection string `json:"collection"`
	Key        string `json:"key"`
	TopSection string `json:"topSection"`
}

// BuildAdoptCandidates evaluates CUE #AdoptCandidates and #DisableBase to
// generate prioritized candidate overlays for adopting one base resource.
func BuildAdoptCandidates(opts AdoptCandidatesOptions) ([]AdoptCandidate, error) {
	base := opts.Base
	if len(base) == 0 {
		return nil, nil
	}

	cueMu.Lock()
	defer cueMu.Unlock()

	loaded := compiledRules()
	if loaded.err != nil {
		return nil, loaded.err
	}

	refs, err := evaluateAdoptCandidates(loaded.root, base, opts.TargetKind, opts.AdoptedKeys, opts.AdoptedSubchartKeys, opts.AdoptedTopSections)
	if err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, nil
	}
	refs = prioritizeAdoptRefs(refs, opts.TargetName)

	// Extract remaining non-null baseline extraDeploy entries minus RemoveExtraKey.
	remainingExtra := map[string]any{}
	if extraMap, ok := opts.CurrentOverlay["extraDeploy"].(map[string]any); ok {
		for k, v := range extraMap {
			if v == nil || k == opts.RemoveExtraKey {
				continue
			}
			remainingExtra[k] = v
		}
	}

	out := make([]AdoptCandidate, 0, len(refs))
	for _, ref := range refs {
		mappedKeys := cloneNestedBoolMap(opts.AdoptedKeys)
		if mappedKeys == nil {
			mappedKeys = map[string]map[string]bool{}
		}
		if len(remainingExtra) > 0 {
			if mappedKeys["extraDeploy"] == nil {
				mappedKeys["extraDeploy"] = map[string]bool{}
			}
			for k := range remainingExtra {
				mappedKeys["extraDeploy"][k] = true
			}
		}
		mappedSubcharts := cloneSubchartBoolMap(opts.AdoptedSubchartKeys)
		preservedTop := maps.Clone(opts.AdoptedTopSections)

		switch {
		case ref.Section != "" && ref.Key != "":
			if mappedKeys[ref.Section] == nil {
				mappedKeys[ref.Section] = map[string]bool{}
			}
			mappedKeys[ref.Section][ref.Key] = true
		case ref.Subchart != "" && ref.Collection != "" && ref.Key != "":
			if mappedSubcharts == nil {
				mappedSubcharts = map[string]map[string]map[string]bool{}
			}
			if mappedSubcharts[ref.Subchart] == nil {
				mappedSubcharts[ref.Subchart] = map[string]map[string]bool{}
			}
			if mappedSubcharts[ref.Subchart][ref.Collection] == nil {
				mappedSubcharts[ref.Subchart][ref.Collection] = map[string]bool{}
			}
			mappedSubcharts[ref.Subchart][ref.Collection][ref.Key] = true
		case ref.TopSection != "":
			if preservedTop == nil {
				preservedTop = map[string]bool{}
			}
			preservedTop[ref.TopSection] = true
		}

		disableMap, err := evaluateDisableBase(loaded.root, base, mappedKeys, mappedSubcharts, preservedTop)
		if err != nil {
			return nil, err
		}

		candOverlay := map[string]any{}
		if len(remainingExtra) > 0 {
			extraCopy := make(map[string]any, len(remainingExtra))
			maps.Copy(extraCopy, remainingExtra)
			candOverlay["extraDeploy"] = extraCopy
		}
		mergeOverlay(candOverlay, disableMap)

		out = append(out, AdoptCandidate{
			Overlay:    candOverlay,
			Section:    ref.Section,
			Subchart:   ref.Subchart,
			Collection: ref.Collection,
			Key:        ref.Key,
			TopSection: ref.TopSection,
		})
	}
	return out, nil
}

func evaluateAdoptCandidates(
	root cue.Value,
	base map[string]any,
	kind string,
	adoptedKeys map[string]map[string]bool,
	adoptedSubcharts map[string]map[string]map[string]bool,
	adoptedTop map[string]bool,
) ([]adoptRef, error) {
	if adoptedKeys == nil {
		adoptedKeys = map[string]map[string]bool{}
	}
	if adoptedSubcharts == nil {
		adoptedSubcharts = map[string]map[string]map[string]bool{}
	}
	if adoptedTop == nil {
		adoptedTop = map[string]bool{}
	}
	inst := root.LookupPath(cue.ParsePath("#AdoptCandidates"))
	inst = fillData(inst, "base", base)
	inst = fillData(inst, "kind", kind)
	inst = fillData(inst, "adoptedKeys", adoptedKeys)
	inst = fillData(inst, "adoptedSubchartKeys", adoptedSubcharts)
	inst = fillData(inst, "adoptedTopSections", adoptedTop)

	candsVal := inst.LookupPath(cue.ParsePath("candidates"))
	if err := candsVal.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("evaluate adopt candidates CUE output: %w", err)
	}
	var refs []adoptRef
	if err := candsVal.Decode(&refs); err != nil {
		return nil, fmt.Errorf("decode adopt candidates CUE output: %w", err)
	}
	return refs, nil
}

func prioritizeAdoptRefs(refs []adoptRef, targetName string) []adoptRef {
	if targetName == "" || len(refs) <= 1 {
		return refs
	}
	preferred := make([]adoptRef, 0, len(refs))
	rest := make([]adoptRef, 0, len(refs))
	for _, r := range refs {
		if r.Key != "" && (r.Key == targetName || strings.HasSuffix(targetName, "-"+r.Key)) {
			preferred = append(preferred, r)
		} else {
			rest = append(rest, r)
		}
	}
	return append(preferred, rest...)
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
