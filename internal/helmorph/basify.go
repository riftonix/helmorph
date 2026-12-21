package helmorph

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"helm.sh/helm/v4/pkg/chart/common/util"
	"sigs.k8s.io/yaml"
)

// BasifyResult holds the extracted common base values YAML and the
// corresponding pruned overlay YAML for each input in order.
type BasifyResult struct {
	Base     []byte
	Overlays [][]byte
}

// Basify extracts a lossless shared base Helm values layer from two or more
// values YAML documents using strict-presence majority matching (N/2 + 1),
// computes pruned overlays, and verifies YAML round-trip and Helm merge/coalesce
// equivalence before returning.
func Basify(inputs [][]byte) (*BasifyResult, error) {
	if len(inputs) < 2 {
		return nil, fmt.Errorf("basify requires at least 2 values inputs, got %d", len(inputs))
	}

	parsed := make([]map[string]any, len(inputs))
	for i, raw := range inputs {
		m, err := parseValuesYAML(raw)
		if err != nil {
			return nil, fmt.Errorf("parse values #%d: %w", i+1, err)
		}
		parsed[i] = m
	}

	threshold := len(parsed)/2 + 1
	baseMap, err := extractCommonMap(parsed, threshold)
	if err != nil {
		return nil, err
	}

	baseYAML, err := yaml.Marshal(baseMap)
	if err != nil {
		return nil, fmt.Errorf("serialize base values: %w", err)
	}

	overlayYAMLs := make([][]byte, len(parsed))
	for i, orig := range parsed {
		pruned, err := subtractBaseMap(orig, baseMap)
		if err != nil {
			return nil, fmt.Errorf("prune overlay #%d: %w", i+1, err)
		}
		data, err := yaml.Marshal(pruned)
		if err != nil {
			return nil, fmt.Errorf("serialize overlay #%d: %w", i+1, err)
		}
		overlayYAMLs[i] = data
	}

	if err := verifyBasifyEquivalence(parsed, baseYAML, overlayYAMLs); err != nil {
		return nil, err
	}

	return &BasifyResult{
		Base:     baseYAML,
		Overlays: overlayYAMLs,
	}, nil
}

func extractCommonMap(layers []map[string]any, threshold int) (map[string]any, error) {
	out := map[string]any{}
	if len(layers) == 0 {
		return out, nil
	}

	for _, key := range slices.Sorted(maps.Keys(layers[0])) {
		if !allHaveKey(layers, key) {
			continue
		}

		var childMaps []map[string]any
		emptyMapCount := 0
		vals := make([]any, len(layers))
		for i, layer := range layers {
			v := layer[key]
			vals[i] = v
			if m, ok := v.(map[string]any); ok {
				childMaps = append(childMaps, m)
				if len(m) == 0 {
					emptyMapCount++
				}
			}
		}

		if len(childMaps) >= threshold {
			if emptyMapCount >= threshold {
				out[key] = map[string]any{}
				continue
			}
			sub, err := extractCommonMap(childMaps, threshold)
			if err != nil {
				return nil, err
			}
			if len(sub) > 0 {
				out[key] = sub
			}
			continue
		}

		winner, found, err := atomicMajority(vals, threshold)
		if err != nil {
			return nil, fmt.Errorf("compare key %q: %w", key, err)
		}
		if found {
			out[key] = deepCopyValue(winner)
		}
	}
	return out, nil
}

func allHaveKey(layers []map[string]any, key string) bool {
	for _, layer := range layers[1:] {
		if _, exists := layer[key]; !exists {
			return false
		}
	}
	return true
}

func atomicMajority(vals []any, threshold int) (any, bool, error) {
	counts := make(map[string]int, len(vals))
	for _, v := range vals {
		if _, isMap := v.(map[string]any); isMap {
			// A map cannot reach threshold here because extractCommonMap handles len(childMaps) >= threshold.
			continue
		}
		key, err := canonicalValueKey(v)
		if err != nil {
			return nil, false, err
		}
		counts[key]++
		if counts[key] >= threshold {
			return v, true, nil
		}
	}
	return nil, false, nil
}

func canonicalValueKey(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func subtractBaseMap(orig, base map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(orig)) {
		origVal := orig[key]
		baseVal, inBase := base[key]
		if !inBase {
			out[key] = deepCopyValue(origVal)
			continue
		}

		origMap, origIsMap := origVal.(map[string]any)
		baseMap, baseIsMap := baseVal.(map[string]any)
		if origIsMap && baseIsMap {
			if len(baseMap) == 0 {
				if len(origMap) > 0 {
					out[key] = deepCopyMap(origMap)
				}
				continue
			}
			sub, err := subtractBaseMap(origMap, baseMap)
			if err != nil {
				return nil, err
			}
			if len(sub) > 0 {
				out[key] = sub
			}
			continue
		}

		equal, err := canonicalValuesEqual(origVal, baseVal)
		if err != nil {
			return nil, fmt.Errorf("compare key %q: %w", key, err)
		}
		if !equal {
			out[key] = deepCopyValue(origVal)
		}
	}
	return out, nil
}

func canonicalValuesEqual(a, b any) (bool, error) {
	ka, err := canonicalValueKey(a)
	if err != nil {
		return false, err
	}
	kb, err := canonicalValueKey(b)
	if err != nil {
		return false, err
	}
	return ka == kb, nil
}

func verifyBasifyEquivalence(originals []map[string]any, baseYAML []byte, overlayYAMLs [][]byte) error {
	roundTrippedBase, err := parseValuesYAML(baseYAML)
	if err != nil {
		return fmt.Errorf("self-check parse base values: %w", err)
	}
	for i, orig := range originals {
		roundTrippedOverlay, err := parseValuesYAML(overlayYAMLs[i])
		if err != nil {
			return fmt.Errorf("self-check parse overlay #%d: %w", i+1, err)
		}

		if err := assertLayerEquivalence(orig, roundTrippedBase, orig, i+1, "original"); err != nil {
			return err
		}
		if err := assertLayerEquivalence(orig, roundTrippedBase, roundTrippedOverlay, i+1, "pruned"); err != nil {
			return err
		}
	}
	return nil
}

func assertLayerEquivalence(expected, base, overlay map[string]any, index int, mode string) error {
	merged := mergeValueMaps(base, overlay)
	if !reflect.DeepEqual(merged, expected) {
		return fmt.Errorf("self-check failed for input #%d (%s): merged values diverge from original", index, mode)
	}

	wantCoalesced := util.CoalesceTables(deepCopyMap(expected), map[string]any{})
	gotCoalesced := util.CoalesceTables(deepCopyMap(merged), map[string]any{})
	if !reflect.DeepEqual(gotCoalesced, wantCoalesced) {
		return fmt.Errorf("self-check failed for input #%d (%s): Helm coalesced values diverge from original", index, mode)
	}
	return nil
}
