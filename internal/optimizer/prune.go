package optimizer

import (
	"maps"
	"slices"
)

// PrunePass transactionally removes keys from the overlay that are satisfied
// by ctx.Base, accepting each removal only when:
//  1. rendering ctx.Base + candidate still satisfies ctx.Verify; and
//  2. ctx.Base itself actually influences the removed key (it does not remain
//     unchanged if the value is absent from ctx.Base and only matched a chart
//     default by coincidence).
type PrunePass struct{}

// Name returns the stable pass name.
func (PrunePass) Name() string {
	return "prune"
}

// Apply returns a copy of state with base-satisfied overlay keys pruned.
func (PrunePass) Apply(ctx Context, state State) (State, error) {
	state.Overlay = Prune(ctx, state.Overlay)
	return state, nil
}

// Prune runs the pruning pass directly on overlay using ctx.
func Prune(ctx Context, overlay map[string]any) map[string]any {
	if ctx.Verify(ctx.Base) {
		return map[string]any{}
	}
	var candidate map[string]any
	if ctx.Copy != nil {
		candidate = ctx.Copy(overlay)
	} else {
		candidate = deepCopyMap(overlay)
	}
	if candidate == nil {
		candidate = map[string]any{}
	}
	verify := func() bool {
		return ctx.Verify(ctx.Merge(ctx.Base, candidate))
	}
	pruneNode(candidate, candidate, nil, ctx, verify)
	return candidate
}

func pruneNode(root, node map[string]any, path []string, ctx Context, verify func() bool) {
	for _, key := range slices.Sorted(maps.Keys(node)) {
		val := node[key]
		keyPath := append(path[:len(path):len(path)], key)
		if child, isMap := val.(map[string]any); isMap && len(child) > 0 {
			// Try removing the entire subtree first (for example, when base already
			// defines the whole workload or container entry).
			delete(node, key)
			if verify() && baseCoversRemoval(ctx, root, node, keyPath, val) {
				continue
			}
			node[key] = val

			pruneNode(root, child, keyPath, ctx, verify)
			if len(child) == 0 {
				delete(node, key)
				if !verify() {
					node[key] = child
				}
			}
			continue
		}

		delete(node, key)
		if verify() && baseCoversRemoval(ctx, root, node, keyPath, val) {
			continue
		}
		node[key] = val
	}
}

func baseCoversRemoval(ctx Context, root, node map[string]any, keyPath []string, removedVal any) bool {
	if len(ctx.Base) == 0 {
		return false
	}
	if nestedKeyExists(ctx.Base, keyPath) {
		return true
	}
	key := keyPath[len(keyPath)-1]
	withoutKey, errWithout := ctx.Render(root)
	node[key] = removedVal
	withKey, errWith := ctx.Render(root)
	delete(node, key)
	if errWithout != nil || errWith != nil || string(withoutKey) != string(withKey) {
		return true
	}
	return baseExplicitlyProvides(ctx, root, removedVal)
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

func baseExplicitlyProvides(ctx Context, root map[string]any, removedVal any) bool {
	s, ok := removedVal.(string)
	if !ok {
		return false
	}
	probe := "__helmorph_base_probe__"
	if s == probe {
		probe = "__helmorph_base_probe_alt__"
	}
	mutatedBase, changed := replaceStringValue(ctx.Base, s, probe)
	if !changed {
		return false
	}
	normal, errNormal := ctx.Render(ctx.Merge(ctx.Base, root))
	perturbed, errPerturbed := ctx.Render(ctx.Merge(mutatedBase, root))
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
