package optimizer

import (
	"maps"
	"slices"
	"strings"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// AdoptBasePass adopts target resources that are already reproduced identically
// by ctx.Base directly from the base layer, removing their baseline extraDeploy
// copies and corresponding base disablements transactionally.
type AdoptBasePass struct{}

// Name returns the stable pass name.
func (AdoptBasePass) Name() string {
	return "adopt-base"
}

// Apply returns a copy of state with base-reproduced target resources adopted.
func (AdoptBasePass) Apply(ctx Context, state State) (State, error) {
	if len(ctx.Base) == 0 || len(state.ExtraDeploy) == 0 || ctx.Verify == nil {
		return state, nil
	}

	// Fast path: base alone reproduces the complete target set.
	if ctx.Verify(ctx.Base) {
		return State{
			Overlay: map[string]any{},
		}, nil
	}

	if ctx.RenderResources == nil || len(ctx.Targets) == 0 {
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

	verifyOverlay := func(ov map[string]any) bool {
		return ctx.Verify(ctx.Merge(ctx.Base, ov))
	}

	for _, key := range matching {
		eKey, stillInExtra := out.ExtraDeploy[key]
		if !stillInExtra {
			continue
		}
		if adoptOneTarget(&out, ctx.Base, key, eKey, copyFn, verifyOverlay) {
			delete(out.ExtraDeploy, key)
		}
	}

	return out, nil
}

func adoptOneTarget(
	state *State,
	base map[string]any,
	key manifest.ResourceKey,
	eKey string,
	copyFn func(map[string]any) map[string]any,
	verify func(map[string]any) bool,
) bool {
	// 1. Standard disableable sections matching key.Kind.
	for _, sec := range candidateDisableableSections(key.Kind) {
		val, exists := state.Overlay[sec]
		if !exists {
			continue
		}
		if val == nil {
			cand := copyFn(state.Overlay)
			removeExtraDeployKey(cand, eKey)
			delete(cand, sec)
			if verify(cand) {
				state.Overlay = cand
				recordAdoptedTop(state, sec)
				return true
			}
			continue
		}
		secMap, ok := val.(map[string]any)
		if !ok {
			continue
		}
		for _, entryKey := range prioritizedKeys(secMap, key.Name) {
			if !isDisabledEntry(secMap[entryKey]) {
				continue
			}
			cand := copyFn(state.Overlay)
			removeExtraDeployKey(cand, eKey)
			removeNestedMapKey(cand, sec, entryKey)
			if verify(cand) {
				state.Overlay = cand
				recordAdoptedKey(state, sec, entryKey)
				return true
			}
		}
	}

	// 2. Nullable entry sections (imagePullSecrets for Secret).
	if key.Kind == "Secret" {
		if secMap, ok := state.Overlay["imagePullSecrets"].(map[string]any); ok {
			for _, entryKey := range prioritizedKeys(secMap, key.Name) {
				if secMap[entryKey] != nil {
					continue
				}
				cand := copyFn(state.Overlay)
				removeExtraDeployKey(cand, eKey)
				removeNestedMapKey(cand, "imagePullSecrets", entryKey)
				if verify(cand) {
					state.Overlay = cand
					recordAdoptedKey(state, "imagePullSecrets", entryKey)
					return true
				}
			}
		}
	}

	// 3. Nullable top sections (envs/envsString for ConfigMap, secretEnvs/secretEnvsString for Secret).
	for _, topSec := range candidateNullableTopSections(key.Kind) {
		if val, exists := state.Overlay[topSec]; exists && val == nil {
			cand := copyFn(state.Overlay)
			removeExtraDeployKey(cand, eKey)
			delete(cand, topSec)
			if verify(cand) {
				state.Overlay = cand
				recordAdoptedTop(state, topSec)
				return true
			}
		}
	}

	// 4. Base extraDeploy entries (nullified in overlay.extraDeploy).
	if extraMap, ok := state.Overlay["extraDeploy"].(map[string]any); ok {
		for _, baseKey := range prioritizedKeys(extraMap, key.Name) {
			if baseKey == eKey || extraMap[baseKey] != nil {
				continue
			}
			cand := copyFn(state.Overlay)
			removeExtraDeployKey(cand, eKey)
			removeExtraDeployKey(cand, baseKey)
			if verify(cand) {
				state.Overlay = cand
				recordAdoptedKey(state, "extraDeploy", baseKey)
				return true
			}
		}
	}

	// 5. Enabled subchart collections (nuc-native-gateway, nuc-victoria-metrics).
	if subchart, col, ok := candidateSubchartCollection(key.Kind); ok {
		if adoptSubchartTarget(state, base, subchart, col, key.Name, eKey, copyFn, verify) {
			return true
		}
	}

	return false
}

func adoptSubchartTarget(
	state *State,
	base map[string]any,
	subchart, col, targetName, eKey string,
	copyFn func(map[string]any) map[string]any,
	verify func(map[string]any) bool,
) bool {
	subOverlay, ok := state.Overlay[subchart].(map[string]any)
	if !ok {
		return false
	}

	// Case A: subchart is currently disabled as a whole (enabled: false).
	// Expand to per-entry null disablements for all non-null base entries and try enabling one key.
	if enabled, hasEnabled := subOverlay["enabled"].(bool); hasEnabled && !enabled {
		expanded := buildExpandedSubchartDisablements(base, subchart)
		colMap, ok := expanded[col].(map[string]any)
		if !ok || len(colMap) == 0 {
			return false
		}
		for _, entryKey := range prioritizedKeys(colMap, targetName) {
			cand := copyFn(state.Overlay)
			removeExtraDeployKey(cand, eKey)
			subCand := deepCopyMap(expanded)
			removeNestedMapKey(subCand, col, entryKey)
			if len(subCand) == 0 {
				delete(cand, subchart)
			} else {
				cand[subchart] = subCand
			}
			if verify(cand) {
				state.Overlay = cand
				recordAdoptedSubchartKey(state, subchart, col, entryKey)
				return true
			}
		}
		return false
	}

	// Case B: subchart was already expanded; try removing a single remaining null entry.
	colMap, ok := subOverlay[col].(map[string]any)
	if !ok {
		return false
	}
	for _, entryKey := range prioritizedKeys(colMap, targetName) {
		if colMap[entryKey] != nil {
			continue
		}
		cand := copyFn(state.Overlay)
		removeExtraDeployKey(cand, eKey)
		subCand := cand[subchart].(map[string]any)
		removeNestedMapKey(subCand, col, entryKey)
		if len(subCand) == 0 {
			delete(cand, subchart)
		}
		if verify(cand) {
			state.Overlay = cand
			recordAdoptedSubchartKey(state, subchart, col, entryKey)
			return true
		}
	}
	return false
}

func buildExpandedSubchartDisablements(base map[string]any, subchart string) map[string]any {
	baseSub, ok := base[subchart].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	out := map[string]any{}
	for _, col := range subchartCollections(subchart) {
		entries, ok := baseSub[col].(map[string]any)
		if !ok || len(entries) == 0 {
			continue
		}
		colNulls := map[string]any{}
		for k, v := range entries {
			if v == nil {
				continue
			}
			if subchart == "nuc-native-gateway" && k == "__helm_docs_example__" {
				continue
			}
			colNulls[k] = nil
		}
		if len(colNulls) > 0 {
			out[col] = colNulls
		}
	}
	return out
}

func candidateDisableableSections(kind string) []string {
	switch kind {
	case "Deployment":
		return []string{"deployments"}
	case "DaemonSet":
		return []string{"daemonSets"}
	case "StatefulSet":
		return []string{"statefulSets"}
	case "Pod":
		return []string{"pods"}
	case "Job":
		return []string{"jobs", "hooks"}
	case "CronJob":
		return []string{"cronJobs"}
	case "Service":
		return []string{"services"}
	case "Ingress":
		return []string{"ingresses"}
	case "NetworkPolicy":
		return []string{"networkPolicies"}
	case "ConfigMap":
		return []string{"configMaps"}
	case "Secret":
		return []string{"secrets"}
	case "SealedSecret":
		return []string{"sealedSecrets"}
	case "HorizontalPodAutoscaler":
		return []string{"hpas"}
	case "PodDisruptionBudget":
		return []string{"pdbs"}
	case "ServiceAccount":
		return []string{"serviceAccount"}
	case "PersistentVolume":
		return []string{"pvs"}
	case "PersistentVolumeClaim":
		return []string{"pvcs"}
	default:
		return nil
	}
}

func candidateNullableTopSections(kind string) []string {
	switch kind {
	case "ConfigMap":
		return []string{"envs", "envsString"}
	case "Secret":
		return []string{"secretEnvs", "secretEnvsString"}
	default:
		return nil
	}
}

func candidateSubchartCollection(kind string) (string, string, bool) {
	switch kind {
	case "BackendTLSPolicy":
		return "nuc-native-gateway", "backendTLSPolicies", true
	case "GatewayClass":
		return "nuc-native-gateway", "gatewayClasses", true
	case "Gateway":
		return "nuc-native-gateway", "gateways", true
	case "GRPCRoute":
		return "nuc-native-gateway", "grpcRoutes", true
	case "HTTPRoute":
		return "nuc-native-gateway", "httpRoutes", true
	case "ListenerSet":
		return "nuc-native-gateway", "listenerSets", true
	case "ReferenceGrant":
		return "nuc-native-gateway", "referenceGrants", true
	case "TLSRoute":
		return "nuc-native-gateway", "tlsRoutes", true
	case "VMAlert":
		return "nuc-victoria-metrics", "vmAlerts", true
	case "VMProbe":
		return "nuc-victoria-metrics", "vmProbes", true
	case "VMRule":
		return "nuc-victoria-metrics", "vmRules", true
	case "VMScrapeConfig":
		return "nuc-victoria-metrics", "vmScrapeConfigs", true
	case "VMServiceScrape":
		return "nuc-victoria-metrics", "vmServiceScrapes", true
	case "VMStaticScrape":
		return "nuc-victoria-metrics", "vmStaticScrapes", true
	default:
		return "", "", false
	}
}

func subchartCollections(subchart string) []string {
	switch subchart {
	case "nuc-native-gateway":
		return []string{
			"backendTLSPolicies",
			"gatewayClasses",
			"gateways",
			"grpcRoutes",
			"httpRoutes",
			"listenerSets",
			"referenceGrants",
			"tlsRoutes",
		}
	case "nuc-victoria-metrics":
		return []string{
			"vmAlerts",
			"vmProbes",
			"vmRules",
			"vmScrapeConfigs",
			"vmServiceScrapes",
			"vmStaticScrapes",
		}
	default:
		return nil
	}
}

func prioritizedKeys(m map[string]any, targetName string) []string {
	keys := slices.Sorted(maps.Keys(m))
	if targetName == "" || len(keys) <= 1 {
		return keys
	}
	preferred := make([]string, 0, len(keys))
	rest := make([]string, 0, len(keys))
	for _, k := range keys {
		if k == targetName || strings.HasSuffix(targetName, "-"+k) {
			preferred = append(preferred, k)
		} else {
			rest = append(rest, k)
		}
	}
	return append(preferred, rest...)
}

func isDisabledEntry(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	disabled, ok := m["disabled"].(bool)
	return ok && disabled
}

func removeExtraDeployKey(overlay map[string]any, key string) {
	removeNestedMapKey(overlay, "extraDeploy", key)
}

func removeNestedMapKey(parent map[string]any, section, key string) {
	secMap, ok := parent[section].(map[string]any)
	if !ok {
		return
	}
	delete(secMap, key)
	if len(secMap) == 0 {
		delete(parent, section)
	}
}

func recordAdoptedKey(state *State, section, key string) {
	if state.AdoptedKeys == nil {
		state.AdoptedKeys = map[string]map[string]bool{}
	}
	if state.AdoptedKeys[section] == nil {
		state.AdoptedKeys[section] = map[string]bool{}
	}
	state.AdoptedKeys[section][key] = true
}

func recordAdoptedSubchartKey(state *State, subchart, col, key string) {
	if state.AdoptedSubchartKeys == nil {
		state.AdoptedSubchartKeys = map[string]map[string]map[string]bool{}
	}
	if state.AdoptedSubchartKeys[subchart] == nil {
		state.AdoptedSubchartKeys[subchart] = map[string]map[string]bool{}
	}
	if state.AdoptedSubchartKeys[subchart][col] == nil {
		state.AdoptedSubchartKeys[subchart][col] = map[string]bool{}
	}
	state.AdoptedSubchartKeys[subchart][col][key] = true
}

func recordAdoptedTop(state *State, section string) {
	if state.AdoptedTopSections == nil {
		state.AdoptedTopSections = map[string]bool{}
	}
	state.AdoptedTopSections[section] = true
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
