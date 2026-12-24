package mapping

import (
	"maps"
	"reflect"
	"slices"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type sectionRuleTracker struct {
	workloadCount  int
	unexplainedAll int
	matchedItems   []any
}

type excessEntry struct {
	item   any
	excess int
}

// ReconcileRenderedWorkloads reconciles additive workload and container lists
// in overlay directly against normalized target and rendered manifests using
// CUE-declared NXS rules (#workloadGeneralSection and #workloadAdditiveLists).
func ReconcileRenderedWorkloads(
	overlay, base map[string]any,
	decisions []ResourceDecision,
	targets map[manifest.ResourceKey]*unstructured.Unstructured,
	rendered []*unstructured.Unstructured,
	adoptedKeys map[string]map[string]bool,
) (map[string]any, bool) {
	if len(overlay) == 0 || len(decisions) == 0 || len(rendered) == 0 {
		return overlay, false
	}

	loaded := compiledRules()
	if loaded.err != nil {
		return overlay, false
	}

	renderedByKey := make(map[manifest.ResourceKey]*unstructured.Unstructured, len(rendered))
	for _, r := range rendered {
		if r == nil {
			continue
		}
		renderedByKey[manifest.KeyOf(r)] = r
	}

	out := deepCopyMap(overlay)
	changed := false
	trackers := map[string]map[string]*sectionRuleTracker{}

	getTracker := func(section, ruleName string) *sectionRuleTracker {
		byRule := trackers[section]
		if byRule == nil {
			byRule = map[string]*sectionRuleTracker{}
			trackers[section] = byRule
		}
		tr := byRule[ruleName]
		if tr == nil {
			tr = &sectionRuleTracker{}
			byRule[ruleName] = tr
		}
		return tr
	}

	for _, d := range decisions {
		if d.IsFallback {
			continue
		}
		if _, isWorkload := loaded.workloadGeneralSection[d.Section]; !isWorkload {
			continue
		}

		for _, rule := range loaded.additiveListRules {
			getTracker(d.Section, rule.Name).workloadCount++
		}

		secMap, ok := out[d.Section].(map[string]any)
		if !ok {
			continue
		}
		entryMap, ok := secMap[d.EntryKey].(map[string]any)
		if !ok {
			continue
		}
		targetRes := targets[d.Key]
		renderedRes := renderedByKey[d.Key]
		if targetRes == nil || renderedRes == nil {
			continue
		}

		_, targetPodSpec := locatePodMetaAndSpec(targetRes.Object, targetRes.GetKind())
		_, renderedPodSpec := locatePodMetaAndSpec(renderedRes.Object, renderedRes.GetKind())
		if targetPodSpec == nil || renderedPodSpec == nil {
			continue
		}

		var baseEntry map[string]any
		if baseSec, ok := base[d.Section].(map[string]any); ok {
			baseEntry, _ = baseSec[d.EntryKey].(map[string]any)
		}

		for _, rule := range loaded.additiveListRules {
			tr := getTracker(d.Section, rule.Name)
			switch rule.Target {
			case "pod":
				targetList, _ := targetPodSpec[rule.ManifestField].([]any)
				renderedList, _ := renderedPodSpec[rule.ManifestField].([]any)
				listChanged, hadUnexplained, matched := reconcileList(
					targetList,
					renderedList,
					entryMap,
					baseEntry,
					baseEntry != nil,
					rule,
				)
				if listChanged {
					changed = true
				}
				if hadUnexplained {
					tr.unexplainedAll++
				}
				tr.matchedItems = append(tr.matchedItems, matched...)

			case "container":
				groups := []string{"containers"}
				if rule.IncludeInitContainers {
					groups = append(groups, "initContainers")
				}
				workloadUnexplained := false
				for _, group := range groups {
					groupChanged, groupUnexplained, groupMatched := reconcileContainerGroup(
						targetPodSpec,
						renderedPodSpec,
						entryMap,
						baseEntry,
						group,
						rule,
					)
					if groupChanged {
						changed = true
					}
					if groupUnexplained {
						workloadUnexplained = true
					}
					tr.matchedItems = append(tr.matchedItems, groupMatched...)
				}
				if workloadUnexplained {
					tr.unexplainedAll++
				}
			}
		}
	}

	// Emit <section>General empty-list overrides when a base family slice causes
	// unexplained excess across every native workload in that section.
	baseGeneric, _ := base["generic"].(map[string]any)
	for _, sec := range slices.Sorted(maps.Keys(trackers)) {
		if len(adoptedKeys[sec]) > 0 {
			continue
		}
		generalKey := loaded.workloadGeneralSection[sec]
		baseGeneral, ok := base[generalKey].(map[string]any)
		if !ok || len(baseGeneral) == 0 {
			continue
		}

		for _, rule := range loaded.additiveListRules {
			if len(rule.GeneralFields) == 0 {
				continue
			}
			tr := trackers[sec][rule.Name]
			if tr == nil || tr.workloadCount == 0 || tr.unexplainedAll < tr.workloadCount {
				continue
			}
			hasGenericSlice := false
			for _, gf := range rule.GenericFields {
				if hasNonEmptySlice(baseGeneric, gf) {
					hasGenericSlice = true
					break
				}
			}
			for _, genField := range rule.GeneralFields {
				baseSlice, ok := baseGeneral[genField].([]any)
				if !ok || len(baseSlice) == 0 {
					continue
				}
				if len(tr.matchedItems) > 0 {
					if !hasGenericSlice || anyItemMatchesBaseSlice(tr.matchedItems, baseSlice) {
						continue
					}
				}
				gm, ok := out[generalKey].(map[string]any)
				if !ok {
					gm = map[string]any{}
					out[generalKey] = gm
				}
				if existing, isSlice := gm[genField].([]any); isSlice && len(existing) == 0 {
					continue
				}
				gm[genField] = []any{}
				changed = true
			}
		}
	}

	if !changed {
		return overlay, false
	}
	return out, true
}

func reconcileContainerGroup(
	targetPodSpec, renderedPodSpec map[string]any,
	overlayEntry, baseEntry map[string]any,
	group string,
	rule additiveListRule,
) (bool, bool, []any) {
	renderedContainers := indexContainersByName(renderedPodSpec[group])
	if len(renderedContainers) == 0 {
		return false, false, nil
	}
	targetContainers := indexContainersByName(targetPodSpec[group])

	overlayContainers, overlayIsMap := resolveOverlayContainers(overlayEntry[group])
	baseContainersMap, baseIsMap := baseEntry[group].(map[string]any)

	changed := false
	hadUnexplained := false
	var matched []any

	for _, name := range slices.Sorted(maps.Keys(renderedContainers)) {
		renderedC := renderedContainers[name]
		targetC := targetContainers[name]
		overlayC := overlayContainers[name]
		if overlayC == nil {
			continue
		}

		var baseC map[string]any
		canMaskBase := false
		if overlayIsMap && baseIsMap {
			if bc, ok := baseContainersMap[name].(map[string]any); ok {
				baseC = bc
				canMaskBase = true
			}
		}

		var targetList []any
		if targetC != nil {
			targetList, _ = targetC[rule.ManifestField].([]any)
		}
		renderedList, _ := renderedC[rule.ManifestField].([]any)

		cChanged, cUnexplained, cMatched := reconcileList(
			targetList,
			renderedList,
			overlayC,
			baseC,
			canMaskBase,
			rule,
		)
		if cChanged {
			changed = true
		}
		if cUnexplained {
			hadUnexplained = true
		}
		matched = append(matched, cMatched...)
	}

	return changed, hadUnexplained, matched
}

func reconcileList(
	targetList, renderedList []any,
	ownerMap, baseOwnerMap map[string]any,
	canMaskBase bool,
	rule additiveListRule,
) (bool, bool, []any) {
	excess := computeExcess(targetList, renderedList)
	if len(excess) == 0 {
		return false, false, nil
	}

	changed := false
	var matched []any

	if localList, ok := ownerMap[rule.OverlayField].([]any); ok && len(localList) > 0 {
		canonLocal := make([]any, len(localList))
		for i, item := range localList {
			canonLocal[i] = manifest.CanonicalizeValue(item)
		}
		drop := make([]bool, len(localList))
		localChanged := false
		visit := func(i int) {
			for j := range excess {
				if excess[j].excess > 0 && reflect.DeepEqual(excess[j].item, canonLocal[i]) {
					drop[i] = true
					excess[j].excess--
					localChanged = true
					matched = append(matched, canonLocal[i])
					return
				}
			}
		}
		if rule.InheritedPosition == "append" {
			for i := len(localList) - 1; i >= 0; i-- {
				visit(i)
			}
		} else {
			for i := 0; i < len(localList); i++ {
				visit(i)
			}
		}

		if localChanged {
			changed = true
			remaining := make([]any, 0, len(localList))
			for i, item := range localList {
				if !drop[i] {
					remaining = append(remaining, item)
				}
			}
			if len(remaining) > 0 {
				ownerMap[rule.OverlayField] = remaining
			} else if canMaskBase && hasNonEmptySlice(baseOwnerMap, rule.OverlayField) {
				ownerMap[rule.OverlayField] = []any{}
			} else {
				delete(ownerMap, rule.OverlayField)
			}
		}
	}

	hadUnexplained := false
	for _, e := range excess {
		if e.excess > 0 {
			hadUnexplained = true
			break
		}
	}

	if hadUnexplained && canMaskBase && baseOwnerMap != nil {
		for _, bf := range rule.BaseLocalFields {
			if _, exists := ownerMap[bf]; exists {
				continue
			}
			if hasNonEmptySlice(baseOwnerMap, bf) {
				ownerMap[bf] = []any{}
				changed = true
			}
		}
	}

	return changed, hadUnexplained, matched
}

func computeExcess(targetList, renderedList []any) []excessEntry {
	if len(renderedList) == 0 {
		return nil
	}
	entries := make([]excessEntry, 0, len(renderedList))
	for _, item := range renderedList {
		found := false
		for i := range entries {
			if reflect.DeepEqual(entries[i].item, item) {
				entries[i].excess++
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, excessEntry{item: item, excess: 1})
		}
	}
	for _, item := range targetList {
		for i := range entries {
			if reflect.DeepEqual(entries[i].item, item) {
				entries[i].excess--
				break
			}
		}
	}
	out := entries[:0]
	for _, e := range entries {
		if e.excess > 0 {
			out = append(out, e)
		}
	}
	return out
}

func indexContainersByName(raw any) map[string]map[string]any {
	slice, ok := raw.([]any)
	if !ok || len(slice) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(slice))
	for _, item := range slice {
		c, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := c["name"].(string); ok && name != "" {
			out[name] = c
		}
	}
	return out
}

func resolveOverlayContainers(raw any) (map[string]map[string]any, bool) {
	switch typed := raw.(type) {
	case map[string]any:
		out := make(map[string]map[string]any, len(typed))
		for name, val := range typed {
			if c, ok := val.(map[string]any); ok {
				out[name] = c
			}
		}
		return out, true
	case []any:
		return indexContainersByName(typed), false
	default:
		return nil, false
	}
}

func hasNonEmptySlice(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	s, ok := m[key].([]any)
	return ok && len(s) > 0
}

func anyItemMatchesBaseSlice(matchedItems []any, baseSlice []any) bool {
	canonBase := make([]any, len(baseSlice))
	for i, item := range baseSlice {
		canonBase[i] = manifest.CanonicalizeValue(item)
	}
	for _, m := range matchedItems {
		for _, b := range canonBase {
			if reflect.DeepEqual(m, b) {
				return true
			}
		}
	}
	return false
}

func deepCopyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return deepCopyMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = deepCopyValue(item)
		}
		return out
	default:
		return v
	}
}
