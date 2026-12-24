package helmorph

import (
	"fmt"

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
