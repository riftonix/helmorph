package helmorph

import (
	"fmt"
	"maps"
	"slices"

	chart "helm.sh/helm/v4/pkg/chart/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func parseValuesYAML(data []byte) (map[string]any, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return map[string]any{}, nil
	}
	values, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("values must be a YAML mapping, got %T", raw)
	}
	return values, nil
}

func parseBaseValues(layers [][]byte) ([]map[string]any, error) {
	parsed := make([]map[string]any, len(layers))
	for i, raw := range layers {
		m, err := parseValuesYAML(raw)
		if err != nil {
			return nil, fmt.Errorf("parse base values #%d: %w", i+1, err)
		}
		parsed[i] = m
	}
	return parsed, nil
}

// mergeValueMaps merges value maps left-to-right using Helm merge semantics
// without mutating any input map or nested collection. Explicit nil entries
// are preserved so Helm's ToRenderValues deletes inherited keys.
func mergeValueMaps(layers ...map[string]any) map[string]any {
	result := map[string]any{}
	for _, layer := range layers {
		if layer == nil {
			continue
		}
		mergeInto(result, layer)
	}
	return result
}

func mergeInto(dst, src map[string]any) {
	for k, srcVal := range src {
		if srcMap, ok := srcVal.(map[string]any); ok {
			if dstVal, exists := dst[k]; exists {
				if dstMap, ok := dstVal.(map[string]any); ok {
					mergeInto(dstMap, srcMap)
					continue
				}
			}
			dst[k] = deepCopyMap(srcMap)
			continue
		}
		dst[k] = deepCopyValue(srcVal)
	}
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

// pruneOverlay transactionally removes keys from overlay that are satisfied by
// mergedBase, accepting each removal only when:
//  1. rendering mergedBase + candidate still matches targets via manifest.VerifySet; and
//  2. mergedBase itself actually influences the removed key (it does not remain
//     unchanged if the value is absent from mergedBase and only matched a chart
//     default by coincidence).
func pruneOverlay(loaded *chart.Chart, mergedBase, overlay map[string]any, targets []*unstructured.Unstructured, releaseName, renderNamespace string) map[string]any {
	if report, err := renderAndVerifySet(loaded, mergedBase, targets, releaseName, renderNamespace); err == nil && report.OK() {
		return map[string]any{}
	}
	candidate := deepCopyMap(overlay)
	verify := func() bool {
		report, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, candidate), targets, releaseName, renderNamespace)
		return err == nil && report.OK()
	}
	pruneNode(candidate, candidate, nil, loaded, mergedBase, targets, releaseName, renderNamespace, verify)
	return candidate
}

func pruneNode(root, node map[string]any, path []string, loaded *chart.Chart, mergedBase map[string]any, targets []*unstructured.Unstructured, releaseName, renderNamespace string, verify func() bool) {
	for _, key := range slices.Sorted(maps.Keys(node)) {
		val := node[key]
		keyPath := append(path[:len(path):len(path)], key)
		if child, isMap := val.(map[string]any); isMap && len(child) > 0 {
			// Try removing the entire subtree first (for example, when base already
			// defines the whole workload or container entry).
			delete(node, key)
			if verify() && baseCoversRemoval(loaded, mergedBase, root, node, keyPath, val, targets, releaseName, renderNamespace) {
				continue
			}
			node[key] = val

			pruneNode(root, child, keyPath, loaded, mergedBase, targets, releaseName, renderNamespace, verify)
			if len(child) == 0 {
				delete(node, key)
				if !verify() {
					node[key] = child
				}
			}
			continue
		}

		delete(node, key)
		if verify() && baseCoversRemoval(loaded, mergedBase, root, node, keyPath, val, targets, releaseName, renderNamespace) {
			continue
		}
		node[key] = val
	}
}

func baseCoversRemoval(loaded *chart.Chart, mergedBase, root, node map[string]any, keyPath []string, removedVal any, targets []*unstructured.Unstructured, releaseName, renderNamespace string) bool {
	if len(mergedBase) == 0 {
		return false
	}
	if nestedKeyExists(mergedBase, keyPath) {
		return true
	}
	key := keyPath[len(keyPath)-1]
	namespace := renderNamespace
	if namespace == "" && len(targets) > 0 {
		namespace = targets[0].GetNamespace()
	}
	if namespace == "" {
		namespace = "default"
	}
	withoutKey, errWithout := renderMap(loaded, root, releaseName, namespace)
	node[key] = removedVal
	withKey, errWith := renderMap(loaded, root, releaseName, namespace)
	delete(node, key)
	if errWithout != nil || errWith != nil || string(withoutKey) != string(withKey) {
		return true
	}
	return baseExplicitlyProvides(loaded, mergedBase, root, removedVal, releaseName, namespace)
}

func nestedKeyExists(m map[string]any, path []string) bool {
	if len(path) == 0 {
		return false
	}
	cur := m
	for i, part := range path {
		val, exists := cur[part]
		if !exists {
			return false
		}
		if i == len(path)-1 {
			return true
		}
		next, ok := val.(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	return false
}

func baseExplicitlyProvides(loaded *chart.Chart, mergedBase, root map[string]any, removedVal any, releaseName, namespace string) bool {
	s, ok := removedVal.(string)
	if !ok {
		return false
	}
	probe := "__helmorph_base_probe__"
	if s == probe {
		probe = "__helmorph_base_probe_alt__"
	}
	mutatedBase, changed := replaceStringValue(mergedBase, s, probe)
	if !changed {
		return false
	}
	normal, errNormal := renderMap(loaded, mergeValueMaps(mergedBase, root), releaseName, namespace)
	perturbed, errPerturbed := renderMap(loaded, mergeValueMaps(mutatedBase, root), releaseName, namespace)
	if errNormal != nil || errPerturbed != nil {
		return true
	}
	return string(normal) != string(perturbed)
}

func replaceStringValue(src map[string]any, target, replacement string) (map[string]any, bool) {
	out := make(map[string]any, len(src))
	changed := false
	for k, v := range src {
		switch typed := v.(type) {
		case string:
			if typed == target {
				out[k] = replacement
				changed = true
			} else {
				out[k] = typed
			}
		case map[string]any:
			sub, subChanged := replaceStringValue(typed, target, replacement)
			out[k] = sub
			if subChanged {
				changed = true
			}
		default:
			out[k] = deepCopyValue(v)
		}
	}
	return out, changed
}
