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
//  1. rendering mergedBase + candidate still strictly matches target; and
//  2. mergedBase itself actually influences the removed key (it does not remain
//     unchanged if the value is absent from mergedBase and only matched a chart
//     default by coincidence).
func pruneOverlay(loaded *chart.Chart, mergedBase, overlay map[string]any, target *unstructured.Unstructured, releaseName, renderNamespace string) map[string]any {
	if renderAndVerify(loaded, mergedBase, target, releaseName, renderNamespace) == nil {
		return map[string]any{}
	}
	candidate := deepCopyMap(overlay)
	verify := func() bool {
		return renderAndVerify(loaded, mergeValueMaps(mergedBase, candidate), target, releaseName, renderNamespace) == nil
	}
	pruneNode(candidate, candidate, loaded, mergedBase, target, releaseName, renderNamespace, verify)
	return candidate
}

func pruneNode(root, node map[string]any, loaded *chart.Chart, mergedBase map[string]any, target *unstructured.Unstructured, releaseName, renderNamespace string, verify func() bool) {
	for _, key := range slices.Sorted(maps.Keys(node)) {
		val := node[key]
		if child, isMap := val.(map[string]any); isMap && len(child) > 0 {
			// Try removing the entire subtree first (for example, when base already
			// defines the whole deployment or container entry).
			delete(node, key)
			if verify() && baseCoversRemoval(loaded, mergedBase, root, node, key, val, target, releaseName, renderNamespace) {
				continue
			}
			node[key] = val

			pruneNode(root, child, loaded, mergedBase, target, releaseName, renderNamespace, verify)
			if len(child) == 0 {
				delete(node, key)
				if !verify() {
					node[key] = child
				}
			}
			continue
		}

		delete(node, key)
		if verify() && baseCoversRemoval(loaded, mergedBase, root, node, key, val, target, releaseName, renderNamespace) {
			continue
		}
		node[key] = val
	}
}

// baseCoversRemoval reports whether mergedBase actually provides the value that
// allowed removing key from node, rather than an untouched chart default doing so.
// It checks two cases:
//  1. Removing key changes the render when mergedBase is absent (so mergedBase is
//     strictly required to keep the render equal).
//  2. Even when a chart default happens to equal the value in mergedBase (e.g.
//     chart defaultImage == "nginx" and mergedBase also explicitly sets
//     defaultImage: "nginx"), removing key from mergedBase's own chart-default
//     override breaks equivalence - detected by checking if mergedBase contains
//     a scalar value equal to removedVal (or for subtrees, mergedBase is required).
func baseCoversRemoval(loaded *chart.Chart, mergedBase, root, node map[string]any, key string, removedVal any, target *unstructured.Unstructured, releaseName, renderNamespace string) bool {
	if len(mergedBase) == 0 {
		return false
	}
	namespace := renderNamespace
	if namespace == "" {
		namespace = target.GetNamespace()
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
	// Chart default alone produced the same render without mergedBase.
	// Still prune if mergedBase explicitly defines a matching value (e.g. defaultImage: nginx)
	// whose perturbation changes the rendered output when key is omitted.
	return baseExplicitlyProvides(loaded, mergedBase, root, removedVal, releaseName, namespace)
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
