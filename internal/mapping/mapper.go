package mapping

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

//go:embed rules/*.cue
var embeddedRules embed.FS

type loadedProgram struct {
	val cue.Value
	err error
}

var (
	cueMu         sync.Mutex
	compiledRules = sync.OnceValue(loadRulesPackage)
)

// MapOptions configures multi-resource NXS 3.2.5 CUE mapping.
type MapOptions struct {
	ReleaseName               string
	RenderNamespace           string
	Base                      map[string]any
	BaseAdditive              map[string]WorkloadAdditive
	ActiveBaseExtraDeploy     map[string]bool
	ForceExtraDeploy          map[manifest.ResourceKey]string
	Strict                    bool
	DisableUnprefixedFallback bool
}

// ResourceDecision records how one input resource was mapped.
type ResourceDecision struct {
	Key        manifest.ResourceKey
	Identity   string
	Section    string
	EntryKey   string
	IsFallback bool
	Reason     string
}

// MapResult holds the generated NXS overlay map and per-resource mapping decisions.
type MapResult struct {
	Overlay   map[string]any
	Decisions []ResourceDecision
}

func loadRulesPackage() loadedProgram {
	const virtualRoot = "/nxs-rules"

	entries, err := fs.ReadDir(embeddedRules, "rules")
	if err != nil {
		return loadedProgram{err: fmt.Errorf("read embedded CUE rules: %w", err)}
	}
	overlay := make(map[string]load.Source, len(entries)+1)
	overlay[path.Join(virtualRoot, "cue.mod", "module.cue")] = load.FromString("module: \"helmorph.local/nxs\"\nlanguage: version: \"v0.16.0\"\n")
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := embeddedRules.ReadFile(path.Join("rules", entry.Name()))
		if err != nil {
			return loadedProgram{err: fmt.Errorf("read embedded rule %q: %w", entry.Name(), err)}
		}
		overlay[path.Join(virtualRoot, entry.Name())] = load.FromBytes(data)
	}

	instances := load.Instances([]string{"."}, &load.Config{
		Dir:        virtualRoot,
		ModuleRoot: virtualRoot,
		Overlay:    overlay,
	})
	if len(instances) != 1 {
		return loadedProgram{err: fmt.Errorf("expected 1 CUE package instance, got %d", len(instances))}
	}
	if err := instances[0].Err; err != nil {
		return loadedProgram{err: fmt.Errorf("load embedded CUE rules: %w", err)}
	}

	cueCtx := cuecontext.New()
	val := cueCtx.BuildInstance(instances[0])
	if err := val.Err(); err != nil {
		return loadedProgram{err: fmt.Errorf("compile embedded CUE rules: %w", err)}
	}
	return loadedProgram{val: val}
}

// MapDeployment maps one apps/v1 Deployment into an NXS overlay values map.
func MapDeployment(input *unstructured.Unstructured, releaseName string, base map[string]any) (map[string]any, error) {
	if input == nil {
		return nil, errors.New("input Deployment is nil")
	}
	res, err := MapResources([]*unstructured.Unstructured{input}, MapOptions{
		ReleaseName:               releaseName,
		RenderNamespace:           input.GetNamespace(),
		Base:                      base,
		Strict:                    true,
		DisableUnprefixedFallback: true,
	})
	if err != nil {
		return nil, err
	}
	return res.Overlay, nil
}

// MapResources maps a set of Kubernetes resources into an NXS 3.2.5 overlay
// values map using embedded CUE rules, automatic releasePrefix: "-" fallback,
// additive base subtraction, base resource disablement, and extraDeploy fallback.
func MapResources(resources []*unstructured.Unstructured, opts MapOptions) (*MapResult, error) {
	if opts.ReleaseName == "" {
		return nil, errors.New("releaseName is required")
	}
	base := opts.Base
	if base == nil {
		base = map[string]any{}
	}

	cueMu.Lock()
	defer cueMu.Unlock()

	loaded := compiledRules()
	if loaded.err != nil {
		return nil, loaded.err
	}

	// Prepare normalized copies for CUE evaluation while retaining originals for extraDeploy.
	pairs := make([]resourcePair, 0, len(resources))
	for _, raw := range resources {
		if raw == nil {
			continue
		}
		norm := manifest.NormalizeResource(raw, opts.RenderNamespace)
		key := manifest.KeyOf(norm)
		pairs = append(pairs, resourcePair{
			raw:  raw,
			norm: norm,
			key:  key,
			id:   manifest.FormatIdentity(key, opts.RenderNamespace),
			rule: ruleForResource(norm),
		})
	}

	// Determine global selector mode and unprefixed fallback.
	useDefaultSelectors, emitDisableDefaultSelectors := resolveSelectorMode(pairs, opts.ForceExtraDeploy, base)
	defaultPrefix, err := evaluatePrefix(loaded.val, map[string]any{
		"releaseName":              opts.ReleaseName,
		"base":                     base,
		"useUnprefixedFallback":    false,
		"useDefaultSelectorLabels": useDefaultSelectors,
	})
	if err != nil {
		return nil, err
	}

	useUnprefixed := false
	if !opts.DisableUnprefixedFallback && !baseHasExplicitReleasePrefix(base) && defaultPrefix != "" {
		for _, p := range pairs {
			if p.rule == "" {
				continue
			}
			if _, forced := opts.ForceExtraDeploy[p.key]; forced {
				continue
			}
			if name := p.norm.GetName(); name != "" && !strings.HasPrefix(name, defaultPrefix) {
				useUnprefixed = true
				break
			}
		}
	}

	effectivePrefix := defaultPrefix
	if useUnprefixed {
		effectivePrefix = ""
	}

	ctxMap := map[string]any{
		"releaseName":              opts.ReleaseName,
		"base":                     base,
		"useUnprefixedFallback":    useUnprefixed,
		"useDefaultSelectorLabels": useDefaultSelectors,
	}

	overlay := map[string]any{}
	mappedKeys := map[string]map[string]bool{}
	decisions := make([]ResourceDecision, 0, len(pairs))

	type fallbackItem struct {
		pair   resourcePair
		reason string
	}
	var fallbacks []fallbackItem

	sectionAdditiveStates := map[string][]additiveMatchState{}
	hasNativeConfigOrSecretWithoutHook := false
	hasNativeConfigOrSecret := false
	hasNativeWorkloadWithoutChecksum := false

	for _, p := range pairs {
		if reason, forced := opts.ForceExtraDeploy[p.key]; forced {
			if opts.Strict {
				return nil, fmt.Errorf("%s: %s", p.id, reason)
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: reason})
			continue
		}

		if p.rule == "" {
			reason := fmt.Sprintf("unsupported resource kind %s %s", p.norm.GetAPIVersion(), p.norm.GetKind())
			if opts.Strict {
				return nil, fmt.Errorf("%s: %s", p.id, reason)
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: reason})
			continue
		}

		sectionHint := sectionForRule(p.rule)
		cueInputObj := p.norm.Object
		var addState additiveMatchState
		if add, hasAdd := opts.BaseAdditive[sectionHint]; hasAdd {
			cleaned, st := subtractWorkloadAdditive(p.norm, add)
			cueInputObj = cleaned.Object
			addState = st
		}

		section, entryKey, entry, mapErr := evaluateResourceRule(loaded.val, p.rule, ctxMap, cueInputObj, p.norm, effectivePrefix, opts.ReleaseName)
		if mapErr != nil {
			if opts.Strict {
				return nil, mapErr
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: mapErr.Error()})
			continue
		}

		secMap, ok := overlay[section].(map[string]any)
		if !ok {
			secMap = map[string]any{}
			overlay[section] = secMap
		}
		secMap[entryKey] = entry

		if mappedKeys[section] == nil {
			mappedKeys[section] = map[string]bool{}
		}
		mappedKeys[section][entryKey] = true

		if _, hasAdd := opts.BaseAdditive[section]; hasAdd {
			sectionAdditiveStates[section] = append(sectionAdditiveStates[section], addState)
		}

		switch section {
		case "configMaps", "secrets":
			hasNativeConfigOrSecret = true
			if _, hasHook := p.raw.GetAnnotations()["helm.sh/hook"]; !hasHook {
				hasNativeConfigOrSecretWithoutHook = true
			}
		case "deployments", "statefulSets", "daemonSets", "pods", "jobs", "cronJobs", "hooks":
			if !hasChecksumPodAnnotation(p.raw) {
				hasNativeWorkloadWithoutChecksum = true
			}
		}

		decisions = append(decisions, ResourceDecision{
			Key:      p.key,
			Identity: p.id,
			Section:  section,
			EntryKey: entryKey,
		})
	}

	// Apply global NXS settings when needed.
	if useUnprefixed {
		overlay["releasePrefix"] = "-"
	}
	if emitDisableDefaultSelectors {
		setGenericField(overlay, "useDefaultSelectorLabels", false)
	}
	if hasNativeConfigOrSecretWithoutHook && !baseHasGenericKey(base, "hookAnnotations") {
		setGenericField(overlay, "hookAnnotations", nil)
	}
	if hasNativeConfigOrSecret && hasNativeWorkloadWithoutChecksum && !baseHasGenericKey(base, "autoRolloutChecksums") {
		setGenericField(overlay, "autoRolloutChecksums", false)
	}

	// Emit <section>General empty overrides when base injects lists absent from all mapped resources of that section.
	for section, states := range sectionAdditiveStates {
		if add, ok := opts.BaseAdditive[section]; ok {
			applyGeneralClearOverrides(overlay, base, section, states, add)
		}
	}

	// Prepare and format extraDeploy fallback entries via CUE #FormatExtraDeploy.
	if len(fallbacks) > 0 {
		usedExtraKeys := map[string]bool{}
		if baseExtra, ok := base["extraDeploy"].(map[string]any); ok {
			for k := range baseExtra {
				usedExtraKeys[k] = true
			}
		}
		extraEntries := make(map[string]any, len(fallbacks))
		if mappedKeys["extraDeploy"] == nil {
			mappedKeys["extraDeploy"] = map[string]bool{}
		}
		for _, fb := range fallbacks {
			eKey := extraDeployKey(fb.pair.raw, opts.RenderNamespace, usedExtraKeys)
			extraEntries[eKey] = prepareExtraDeploy(fb.pair.raw, opts.RenderNamespace)
			mappedKeys["extraDeploy"][eKey] = true
			decisions = append(decisions, ResourceDecision{
				Key:        fb.pair.key,
				Identity:   fb.pair.id,
				Section:    "extraDeploy",
				EntryKey:   eKey,
				IsFallback: true,
				Reason:     fb.reason,
			})
		}
		extraMap, err := evaluateFormatExtraDeploy(loaded.val, extraEntries)
		if err != nil {
			return nil, err
		}
		mergeOverlay(overlay, extraMap)
	}

	// Compute disablements for extraneous base resources via CUE #DisableBase.
	disableMap, err := evaluateDisableBase(loaded.val, base, mappedKeys, opts.ActiveBaseExtraDeploy)
	if err != nil {
		return nil, err
	}
	mergeOverlay(overlay, disableMap)

	return &MapResult{
		Overlay:   overlay,
		Decisions: decisions,
	}, nil
}

func ruleForResource(res *unstructured.Unstructured) string {
	apiVersion := res.GetAPIVersion()
	kind := res.GetKind()
	switch {
	case apiVersion == "apps/v1" && kind == "Deployment":
		return "#MapDeployment"
	case apiVersion == "apps/v1" && kind == "StatefulSet":
		return "#MapStatefulSet"
	case apiVersion == "apps/v1" && kind == "DaemonSet":
		return "#MapDaemonSet"
	case apiVersion == "v1" && kind == "Pod":
		return "#MapPod"
	case apiVersion == "batch/v1" && kind == "Job":
		if _, isHook := res.GetAnnotations()["helm.sh/hook"]; isHook {
			return "#MapHook"
		}
		return "#MapJob"
	case apiVersion == "batch/v1" && kind == "CronJob":
		return "#MapCronJob"
	case apiVersion == "v1" && kind == "Service":
		return "#MapService"
	case apiVersion == "networking.k8s.io/v1" && kind == "Ingress":
		return "#MapIngress"
	case apiVersion == "networking.k8s.io/v1" && kind == "NetworkPolicy":
		return "#MapNetworkPolicy"
	case apiVersion == "v1" && kind == "ConfigMap":
		return "#MapConfigMap"
	case apiVersion == "v1" && kind == "Secret":
		return "#MapSecret"
	case (apiVersion == "autoscaling/v2" || apiVersion == "autoscaling/v2beta2") && kind == "HorizontalPodAutoscaler":
		return "#MapHPA"
	case apiVersion == "policy/v1" && kind == "PodDisruptionBudget":
		return "#MapPDB"
	case apiVersion == "v1" && kind == "ServiceAccount":
		return "#MapServiceAccount"
	case apiVersion == "v1" && kind == "PersistentVolumeClaim":
		return "#MapPVC"
	case apiVersion == "v1" && kind == "PersistentVolume":
		return "#MapPV"
	default:
		return ""
	}
}

func sectionForRule(rule string) string {
	switch rule {
	case "#MapDeployment":
		return "deployments"
	case "#MapStatefulSet":
		return "statefulSets"
	case "#MapDaemonSet":
		return "daemonSets"
	case "#MapPod":
		return "pods"
	case "#MapJob":
		return "jobs"
	case "#MapHook":
		return "hooks"
	case "#MapCronJob":
		return "cronJobs"
	case "#MapService":
		return "services"
	case "#MapIngress":
		return "ingresses"
	case "#MapNetworkPolicy":
		return "networkPolicies"
	case "#MapConfigMap":
		return "configMaps"
	case "#MapSecret":
		return "secrets"
	case "#MapHPA":
		return "hpas"
	case "#MapPDB":
		return "pdbs"
	case "#MapServiceAccount":
		return "serviceAccount"
	case "#MapPVC":
		return "pvcs"
	case "#MapPV":
		return "pvs"
	default:
		return ""
	}
}

func evaluatePrefix(root cue.Value, ctxMap map[string]any) (string, error) {
	def := root.LookupPath(cue.ParsePath("#EffectivePrefix")).FillPath(cue.ParsePath("ctx"), ctxMap)
	prefix, err := def.LookupPath(cue.ParsePath("prefix")).String()
	if err != nil {
		return "", fmt.Errorf("evaluate NXS effective prefix: %w", err)
	}
	return prefix, nil
}

func evaluateResourceRule(
	root cue.Value,
	ruleName string,
	ctxMap map[string]any,
	inputObj map[string]any,
	res *unstructured.Unstructured,
	effectivePrefix string,
	releaseName string,
) (string, string, map[string]any, error) {
	def := root.LookupPath(cue.ParsePath(ruleName))
	if !def.Exists() {
		return "", "", nil, fmt.Errorf("unknown CUE rule %s", ruleName)
	}
	inst := def.FillPath(cue.ParsePath("ctx"), ctxMap).FillPath(cue.ParsePath("in"), inputObj)

	keyVal := inst.LookupPath(cue.ParsePath("key"))
	if err := keyVal.Validate(cue.Concrete(true)); err != nil {
		if effectivePrefix != "" && (!strings.HasPrefix(res.GetName(), effectivePrefix) || strings.TrimPrefix(res.GetName(), effectivePrefix) == "") {
			return "", "", nil, fmt.Errorf("%s metadata.name %q does not match effective NXS naming prefix %q for release %q (set releasePrefix in --base-values or rename the %s): %w",
				res.GetKind(), res.GetName(), effectivePrefix, releaseName, res.GetKind(), err)
		}
		return "", "", nil, fmt.Errorf("resolve key for %s/%s: %w", res.GetKind(), res.GetName(), err)
	}
	if err := inst.Validate(cue.Concrete(true)); err != nil {
		return "", "", nil, fmt.Errorf("map %s/%s: %w", res.GetKind(), res.GetName(), err)
	}

	section, err := inst.LookupPath(cue.ParsePath("section")).String()
	if err != nil {
		return "", "", nil, fmt.Errorf("decode section for %s/%s: %w", res.GetKind(), res.GetName(), err)
	}
	entryKey, err := keyVal.String()
	if err != nil {
		return "", "", nil, fmt.Errorf("decode key for %s/%s: %w", res.GetKind(), res.GetName(), err)
	}
	entryVal := inst.LookupPath(cue.ParsePath("entry"))
	if err := entryVal.Validate(cue.Concrete(true)); err != nil {
		return "", "", nil, fmt.Errorf("evaluate entry for %s/%s: %w", res.GetKind(), res.GetName(), err)
	}
	var entry map[string]any
	if err := entryVal.Decode(&entry); err != nil {
		return "", "", nil, fmt.Errorf("decode entry for %s/%s: %w", res.GetKind(), res.GetName(), err)
	}
	return section, entryKey, entry, nil
}

func evaluateFormatExtraDeploy(root cue.Value, entries map[string]any) (map[string]any, error) {
	inst := root.LookupPath(cue.ParsePath("#FormatExtraDeploy")).FillPath(cue.ParsePath("entries"), entries)
	outVal := inst.LookupPath(cue.ParsePath("output"))
	if err := outVal.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("evaluate extraDeploy CUE output: %w", err)
	}
	var out map[string]any
	if err := outVal.Decode(&out); err != nil {
		return nil, fmt.Errorf("decode extraDeploy CUE output: %w", err)
	}
	return out, nil
}

func evaluateDisableBase(root cue.Value, base map[string]any, mappedKeys map[string]map[string]bool, activeExtraDeploy map[string]bool) (map[string]any, error) {
	filterExtra := activeExtraDeploy != nil
	activeMap := activeExtraDeploy
	if activeMap == nil {
		activeMap = map[string]bool{}
	}
	inst := root.LookupPath(cue.ParsePath("#DisableBase")).
		FillPath(cue.ParsePath("base"), base).
		FillPath(cue.ParsePath("mappedKeys"), mappedKeys).
		FillPath(cue.ParsePath("filterExtraDeploy"), filterExtra).
		FillPath(cue.ParsePath("activeExtraDeploy"), activeMap)

	outVal := inst.LookupPath(cue.ParsePath("output"))
	if err := outVal.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("evaluate disablement CUE output: %w", err)
	}
	var out map[string]any
	if err := outVal.Decode(&out); err != nil {
		return nil, fmt.Errorf("decode disablement CUE output: %w", err)
	}
	return out, nil
}

type resourcePair struct {
	raw  *unstructured.Unstructured
	norm *unstructured.Unstructured
	key  manifest.ResourceKey
	id   string
	rule string
}

func resolveSelectorMode(pairs []resourcePair, forced map[manifest.ResourceKey]string, base map[string]any) (useDefault bool, emitFalse bool) {
	if gen, ok := base["generic"].(map[string]any); ok {
		if raw, exists := gen["useDefaultSelectorLabels"]; exists {
			if b, isBool := raw.(bool); isBool {
				return b, false
			}
		}
	}
	for _, p := range pairs {
		if p.rule == "" {
			continue
		}
		if _, isForced := forced[p.key]; isForced {
			continue
		}
		sel := extractSelectorMap(p.norm)
		if len(sel) == 0 {
			continue
		}
		_, hasName := sel["app.kubernetes.io/name"]
		_, hasInst := sel["app.kubernetes.io/instance"]
		if !hasName || !hasInst {
			return false, true
		}
	}
	return true, false
}

func extractSelectorMap(res *unstructured.Unstructured) map[string]any {
	switch res.GetKind() {
	case "Deployment", "StatefulSet", "DaemonSet", "PodDisruptionBudget":
		m, found, _ := unstructured.NestedMap(res.Object, "spec", "selector", "matchLabels")
		if found {
			return m
		}
	case "Service":
		m, found, _ := unstructured.NestedMap(res.Object, "spec", "selector")
		if found {
			return m
		}
	}
	return nil
}

func baseHasExplicitReleasePrefix(base map[string]any) bool {
	if raw, ok := base["releasePrefix"]; ok {
		if s, isStr := raw.(string); isStr && s != "" {
			return true
		}
	}
	return false
}

func baseHasGenericKey(base map[string]any, key string) bool {
	gen, ok := base["generic"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := gen[key]
	return exists
}

func setGenericField(overlay map[string]any, key string, val any) {
	gen, ok := overlay["generic"].(map[string]any)
	if !ok {
		gen = map[string]any{}
		overlay["generic"] = gen
	}
	gen[key] = val
}

func hasChecksumPodAnnotation(res *unstructured.Unstructured) bool {
	podMeta, _ := locatePodMetaAndSpec(res.Object, res.GetKind())
	if podMeta == nil {
		return false
	}
	anns, ok := podMeta["annotations"].(map[string]any)
	if !ok {
		return false
	}
	for k := range anns {
		if strings.HasPrefix(k, "checksum/") {
			return true
		}
	}
	return false
}

func mergeOverlay(dst, src map[string]any) {
	for k, v := range src {
		if srcMap, ok := v.(map[string]any); ok {
			if dstMap, ok := dst[k].(map[string]any); ok {
				maps.Copy(dstMap, srcMap)
				continue
			}
			copied := make(map[string]any, len(srcMap))
			maps.Copy(copied, srcMap)
			dst[k] = copied
			continue
		}
		dst[k] = v
	}
}
