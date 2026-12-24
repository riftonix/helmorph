package mapping

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

//go:embed rules
var embeddedRules embed.FS

type additiveListRule struct {
	Name                  string   `json:"-"`
	ManifestField         string   `json:"manifestField"`
	OverlayField          string   `json:"overlayField"`
	Target                string   `json:"target"`
	IncludeInitContainers bool     `json:"includeInitContainers"`
	InheritedPosition     string   `json:"inheritedPosition"`
	BaseLocalFields       []string `json:"baseLocalFields"`
	GeneralFields         []string `json:"generalFields"`
	GenericFields         []string `json:"genericFields"`
}

type loadedProgram struct {
	root                   cue.Value
	packages               map[string]cue.Value
	workloadGeneralSection map[string]string
	additiveListRules      []additiveListRule
	err                    error
}

var (
	cueMu         sync.Mutex
	compiledRules = sync.OnceValue(loadRulesPackage)
)

// MapOptions configures multi-resource NXS CUE mapping.
type MapOptions struct {
	ReleaseName                        string
	RenderNamespace                    string
	Base                               map[string]any
	PreservedBaseKeys                  map[string]map[string]bool
	PreservedSubchartKeys              map[string]map[string]map[string]bool
	PreservedTopSections               map[string]bool
	HasExternalWorkloadWithoutChecksum bool
	ForceExtraDeploy                   map[manifest.ResourceKey]string
	Strict                             bool
	DisableUnprefixedFallback          bool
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

	overlay := map[string]load.Source{
		path.Join(virtualRoot, "cue.mod", "module.cue"): load.FromString("module: \"helmorph.local/nxs\"\nlanguage: version: \"v0.16.0\"\n"),
	}
	err := fs.WalkDir(embeddedRules, "rules", func(entryPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(entryPath, ".cue") {
			return nil
		}
		data, err := embeddedRules.ReadFile(entryPath)
		if err != nil {
			return fmt.Errorf("read embedded rule %q: %w", entryPath, err)
		}
		relPath := strings.TrimPrefix(entryPath, "rules/")
		overlay[path.Join(virtualRoot, relPath)] = load.FromBytes(data)
		return nil
	})
	if err != nil {
		return loadedProgram{err: fmt.Errorf("read embedded CUE rules: %w", err)}
	}

	instances := load.Instances([]string{".", "./subcharts/..."}, &load.Config{
		Dir:        virtualRoot,
		ModuleRoot: virtualRoot,
		Overlay:    overlay,
	})
	if len(instances) == 0 {
		return loadedProgram{err: errors.New("expected at least 1 CUE package instance, got 0")}
	}

	cueCtx := cuecontext.New()
	packages := make(map[string]cue.Value, len(instances))
	for _, inst := range instances {
		if err := inst.Err; err != nil {
			return loadedProgram{err: fmt.Errorf("load embedded CUE rules (%s): %w", inst.Dir, err)}
		}
		val := cueCtx.BuildInstance(inst)
		if err := val.Err(); err != nil {
			return loadedProgram{err: fmt.Errorf("compile embedded CUE rules (%s): %w", inst.Dir, err)}
		}
		pkgKey := strings.TrimPrefix(path.Clean(inst.Dir), virtualRoot)
		pkgKey = strings.TrimPrefix(pkgKey, "/")
		packages[pkgKey] = val
	}

	root, ok := packages[""]
	if !ok {
		return loadedProgram{err: errors.New("missing root nxs CUE package")}
	}

	var generalSections map[string]string
	if err := root.LookupPath(cue.ParsePath("#workloadGeneralSection")).Decode(&generalSections); err != nil {
		return loadedProgram{err: fmt.Errorf("decode #workloadGeneralSection: %w", err)}
	}
	var rawRules map[string]additiveListRule
	if err := root.LookupPath(cue.ParsePath("#workloadAdditiveLists")).Decode(&rawRules); err != nil {
		return loadedProgram{err: fmt.Errorf("decode #workloadAdditiveLists: %w", err)}
	}
	rules := make([]additiveListRule, 0, len(rawRules))
	for _, name := range slices.Sorted(maps.Keys(rawRules)) {
		r := rawRules[name]
		r.Name = name
		rules = append(rules, r)
	}

	return loadedProgram{
		root:                   root,
		packages:               packages,
		workloadGeneralSection: generalSections,
		additiveListRules:      rules,
	}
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

// MapResources maps a set of Kubernetes resources into an NXS overlay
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
	defaultPrefix, err := evaluatePrefix(loaded.root, map[string]any{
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
			if p.rule.def == "" || p.rule.literalName {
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
	for sec, keys := range opts.PreservedBaseKeys {
		if len(keys) == 0 {
			continue
		}
		mappedKeys[sec] = make(map[string]bool, len(keys))
		for k, v := range keys {
			if v {
				mappedKeys[sec][k] = true
			}
		}
	}
	mappedSubchartKeys := map[string]map[string]map[string]bool{}
	for sub, cols := range opts.PreservedSubchartKeys {
		if len(cols) == 0 {
			continue
		}
		mappedSubchartKeys[sub] = make(map[string]map[string]bool, len(cols))
		for col, keys := range cols {
			if len(keys) == 0 {
				continue
			}
			mappedSubchartKeys[sub][col] = make(map[string]bool, len(keys))
			for k, v := range keys {
				if v {
					mappedSubchartKeys[sub][col][k] = true
				}
			}
		}
	}
	decisions := make([]ResourceDecision, 0, len(pairs))

	type subchartNameKey struct {
		subchart string
		section  string
		name     string
	}
	subchartNameCounts := map[subchartNameKey]int{}
	for _, p := range pairs {
		if !p.rule.disambiguateKey {
			continue
		}
		if _, forced := opts.ForceExtraDeploy[p.key]; forced {
			continue
		}
		subchartNameCounts[subchartNameKey{
			subchart: p.rule.subchart,
			section:  p.rule.section,
			name:     p.norm.GetName(),
		}]++
	}

	type fallbackItem struct {
		pair   resourcePair
		reason string
	}
	var fallbacks []fallbackItem

	hasNativeConfigOrSecretWithoutHook := false
	hasNativeConfigOrSecret := false
	hasNativeWorkloadWithoutChecksum := opts.HasExternalWorkloadWithoutChecksum

	for _, p := range pairs {
		if reason, forced := opts.ForceExtraDeploy[p.key]; forced {
			if opts.Strict {
				return nil, fmt.Errorf("%s: %s", p.id, reason)
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: reason})
			continue
		}

		if p.rule.def == "" {
			reason := fmt.Sprintf("unsupported resource kind %s %s", p.norm.GetAPIVersion(), p.norm.GetKind())
			if opts.Strict {
				return nil, fmt.Errorf("%s: %s", p.id, reason)
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: reason})
			continue
		}

		section, entryKey, entry, mapErr := evaluateResourceRule(loaded, p.rule, ctxMap, p.norm.Object, p.norm, effectivePrefix, opts.ReleaseName)
		if mapErr != nil {
			if opts.Strict {
				return nil, mapErr
			}
			fallbacks = append(fallbacks, fallbackItem{pair: p, reason: mapErr.Error()})
			continue
		}

		if p.rule.subchart != "" {
			subMap, ok := overlay[p.rule.subchart].(map[string]any)
			if !ok {
				subMap = map[string]any{}
				overlay[p.rule.subchart] = subMap
			}
			subMap["enabled"] = true
			secMap, ok := subMap[section].(map[string]any)
			if !ok {
				secMap = map[string]any{}
				subMap[section] = secMap
			}
			if p.rule.disambiguateKey {
				nameCount := subchartNameCounts[subchartNameKey{
					subchart: p.rule.subchart,
					section:  section,
					name:     p.norm.GetName(),
				}]
				if nameCount > 1 && p.norm.GetNamespace() != "" {
					entryKey = p.norm.GetNamespace() + "-" + entryKey
				}
				if _, exists := secMap[entryKey]; exists {
					baseKey := entryKey
					if ns := p.norm.GetNamespace(); ns != "" && !strings.HasPrefix(baseKey, ns+"-") {
						baseKey = ns + "-" + baseKey
					} else if opts.RenderNamespace != "" && !strings.HasPrefix(baseKey, opts.RenderNamespace+"-") {
						baseKey = opts.RenderNamespace + "-" + baseKey
					}
					candidate := baseKey
					for i := 2; ; i++ {
						if _, taken := secMap[candidate]; !taken {
							break
						}
						candidate = fmt.Sprintf("%s-%d", baseKey, i)
					}
					entryKey = candidate
				}
			}
			secMap[entryKey] = entry

			if mappedSubchartKeys[p.rule.subchart] == nil {
				mappedSubchartKeys[p.rule.subchart] = map[string]map[string]bool{}
			}
			if mappedSubchartKeys[p.rule.subchart][section] == nil {
				mappedSubchartKeys[p.rule.subchart][section] = map[string]bool{}
			}
			mappedSubchartKeys[p.rule.subchart][section][entryKey] = true

			decisions = append(decisions, ResourceDecision{
				Key:      p.key,
				Identity: p.id,
				Section:  p.rule.subchart + "." + section,
				EntryKey: entryKey,
			})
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

	// Keep arbitrary fallback manifests out of the native CUE rules.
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
		overlay["extraDeploy"] = extraEntries
	}

	// Compute disablements for extraneous base resources via CUE #DisableBase.
	disableMap, err := evaluateDisableBase(loaded.root, base, mappedKeys, mappedSubchartKeys, opts.PreservedTopSections)
	if err != nil {
		return nil, err
	}
	mergeOverlay(overlay, disableMap)

	return &MapResult{
		Overlay:   overlay,
		Decisions: decisions,
	}, nil
}

type ruleSpec struct {
	pkg             string
	def             string
	subchart        string
	section         string
	literalName     bool
	escapeSpecTpl   bool
	disambiguateKey bool
}

func ruleForResource(res *unstructured.Unstructured) ruleSpec {
	apiVersion := res.GetAPIVersion()
	kind := res.GetKind()
	switch {
	case apiVersion == "apps/v1" && kind == "Deployment":
		return ruleSpec{def: "#MapDeployment", section: "deployments"}
	case apiVersion == "apps/v1" && kind == "StatefulSet":
		return ruleSpec{def: "#MapStatefulSet", section: "statefulSets"}
	case apiVersion == "apps/v1" && kind == "DaemonSet":
		return ruleSpec{def: "#MapDaemonSet", section: "daemonSets"}
	case apiVersion == "v1" && kind == "Pod":
		return ruleSpec{def: "#MapPod", section: "pods"}
	case apiVersion == "batch/v1" && kind == "Job":
		if _, isHook := res.GetAnnotations()["helm.sh/hook"]; isHook {
			return ruleSpec{def: "#MapHook", section: "hooks"}
		}
		return ruleSpec{def: "#MapJob", section: "jobs"}
	case apiVersion == "batch/v1" && kind == "CronJob":
		return ruleSpec{def: "#MapCronJob", section: "cronJobs"}
	case apiVersion == "v1" && kind == "Service":
		return ruleSpec{def: "#MapService", section: "services"}
	case apiVersion == "networking.k8s.io/v1" && kind == "Ingress":
		return ruleSpec{def: "#MapIngress", section: "ingresses"}
	case apiVersion == "networking.k8s.io/v1" && kind == "NetworkPolicy":
		return ruleSpec{def: "#MapNetworkPolicy", section: "networkPolicies"}
	case apiVersion == "v1" && kind == "ConfigMap":
		return ruleSpec{def: "#MapConfigMap", section: "configMaps"}
	case apiVersion == "v1" && kind == "Secret":
		return ruleSpec{def: "#MapSecret", section: "secrets"}
	case (apiVersion == "autoscaling/v2" || apiVersion == "autoscaling/v2beta2") && kind == "HorizontalPodAutoscaler":
		return ruleSpec{def: "#MapHPA", section: "hpas"}
	case apiVersion == "policy/v1" && kind == "PodDisruptionBudget":
		return ruleSpec{def: "#MapPDB", section: "pdbs"}
	case apiVersion == "v1" && kind == "ServiceAccount":
		return ruleSpec{def: "#MapServiceAccount", section: "serviceAccount"}
	case apiVersion == "v1" && kind == "PersistentVolumeClaim":
		return ruleSpec{def: "#MapPVC", section: "pvcs"}
	case apiVersion == "v1" && kind == "PersistentVolume":
		return ruleSpec{def: "#MapPV", section: "pvs"}
	case (apiVersion == "gateway.networking.k8s.io/v1" || apiVersion == "gateway.networking.k8s.io/v1beta1") && kind == "HTTPRoute":
		return ruleSpec{
			pkg:           "subcharts/nuc_native_gateway",
			def:           "#MapHTTPRoute",
			subchart:      "nuc-native-gateway",
			section:       "httpRoutes",
			literalName:   true,
			escapeSpecTpl: true,
		}
	case apiVersion == "operator.victoriametrics.com/v1beta1" && kind == "VMServiceScrape":
		return ruleSpec{
			pkg:             "subcharts/nuc_victoria_metrics",
			def:             "#MapVMServiceScrape",
			subchart:        "nuc-victoria-metrics",
			section:         "vmServiceScrapes",
			literalName:     true,
			escapeSpecTpl:   false,
			disambiguateKey: true,
		}
	default:
		return ruleSpec{}
	}
}

// fillData preserves explicit nulls in manifests and base values. Passing Go
// data directly to FillPath would turn nil into the incomplete CUE value _.
func fillData(v cue.Value, field string, data any) cue.Value {
	encoded := v.Context().Encode(data, cue.NilIsAny(false))
	return v.FillPath(cue.MakePath(cue.Str(field)), encoded)
}

func evaluatePrefix(root cue.Value, ctxMap map[string]any) (string, error) {
	def := fillData(root.LookupPath(cue.ParsePath("#EffectivePrefix")), "ctx", ctxMap)
	prefix, err := def.LookupPath(cue.ParsePath("prefix")).String()
	if err != nil {
		return "", fmt.Errorf("evaluate NXS effective prefix: %w", err)
	}
	return prefix, nil
}

func evaluateResourceRule(
	loaded loadedProgram,
	rule ruleSpec,
	ctxMap map[string]any,
	inputObj map[string]any,
	res *unstructured.Unstructured,
	effectivePrefix string,
	releaseName string,
) (string, string, map[string]any, error) {
	pkgVal, ok := loaded.packages[rule.pkg]
	if !ok {
		return "", "", nil, fmt.Errorf("unknown CUE package %q for rule %s", rule.pkg, rule.def)
	}
	def := pkgVal.LookupPath(cue.ParsePath(rule.def))
	if !def.Exists() {
		return "", "", nil, fmt.Errorf("unknown CUE rule %s", rule.def)
	}
	inst := fillData(def, "ctx", ctxMap)
	inst = fillData(inst, "in", inputObj)

	keyVal := inst.LookupPath(cue.ParsePath("key"))
	if err := keyVal.Validate(cue.Concrete(true)); err != nil {
		if !rule.literalName && effectivePrefix != "" && (!strings.HasPrefix(res.GetName(), effectivePrefix) || strings.TrimPrefix(res.GetName(), effectivePrefix) == "") {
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
	if rule.escapeSpecTpl {
		if spec, exists := entry["spec"]; exists && spec != nil {
			entry["spec"] = escapeHelmTemplates(spec)
		}
	}
	return section, entryKey, entry, nil
}

func evaluateDisableBase(
	root cue.Value,
	base map[string]any,
	mappedKeys map[string]map[string]bool,
	mappedSubchartKeys map[string]map[string]map[string]bool,
	preservedTopSections map[string]bool,
) (map[string]any, error) {
	if mappedSubchartKeys == nil {
		mappedSubchartKeys = map[string]map[string]map[string]bool{}
	}
	if preservedTopSections == nil {
		preservedTopSections = map[string]bool{}
	}
	inst := root.LookupPath(cue.ParsePath("#DisableBase"))
	inst = fillData(inst, "base", base)
	inst = fillData(inst, "mappedKeys", mappedKeys)
	inst = fillData(inst, "mappedSubchartKeys", mappedSubchartKeys)
	inst = fillData(inst, "preservedTopSections", preservedTopSections)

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
	rule ruleSpec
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
		if p.rule.def == "" {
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

// SelectorNameOverride suggests a name only when at least two selectors agree.
// The caller must verify the full render before accepting the suggestion.
func SelectorNameOverride(resources []*unstructured.Unstructured, opts MapOptions) string {
	if _, explicit := opts.Base["nameOverride"]; explicit || baseHasGenericKey(opts.Base, "fullnameOverride") {
		return ""
	}
	var candidate string
	count := 0
	for _, res := range resources {
		if res == nil || ruleForResource(res).def == "" {
			continue
		}
		selector := extractSelectorMap(res)
		if len(selector) == 0 {
			continue
		}
		name, _ := selector["app.kubernetes.io/name"].(string)
		if name == "" || name == opts.ReleaseName || (candidate != "" && name != candidate) {
			return ""
		}
		candidate = name
		count++
	}
	if count < 2 {
		return ""
	}
	return candidate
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

// IsWorkloadWithoutChecksum reports whether res is a Kubernetes workload
// subject to NXS autoRolloutChecksums that has no checksum/* pod annotation.
func IsWorkloadWithoutChecksum(res *unstructured.Unstructured) bool {
	if res == nil {
		return false
	}
	switch res.GetKind() {
	case "Deployment", "StatefulSet", "DaemonSet", "Pod", "Job", "CronJob":
		return !hasChecksumPodAnnotation(res)
	default:
		return false
	}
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

// OwningResourceKeys finds natively mapped resources that may have produced an
// unexpected side-effect resource (such as NXS's auto-generated headless Service
// for an enabled StatefulSet).
func OwningResourceKeys(decisions []ResourceDecision, unexpected manifest.ResourceKey) []manifest.ResourceKey {
	if unexpected.Kind != "Service" {
		return nil
	}
	var owners []manifest.ResourceKey
	for _, d := range decisions {
		if !d.IsFallback && d.Section == "statefulSets" {
			owners = append(owners, d.Key)
		}
	}
	return owners
}

func locatePodMetaAndSpec(obj map[string]any, kind string) (map[string]any, map[string]any) {
	switch kind {
	case "Pod":
		meta, _ := obj["metadata"].(map[string]any)
		spec, _ := obj["spec"].(map[string]any)
		return meta, spec
	case "CronJob":
		spec, _ := obj["spec"].(map[string]any)
		jt, _ := spec["jobTemplate"].(map[string]any)
		js, _ := jt["spec"].(map[string]any)
		tmpl, _ := js["template"].(map[string]any)
		meta, _ := tmpl["metadata"].(map[string]any)
		ps, _ := tmpl["spec"].(map[string]any)
		return meta, ps
	default:
		spec, _ := obj["spec"].(map[string]any)
		tmpl, _ := spec["template"].(map[string]any)
		meta, _ := tmpl["metadata"].(map[string]any)
		ps, _ := tmpl["spec"].(map[string]any)
		return meta, ps
	}
}

func mergeOverlay(dst, src map[string]any) {
	for k, v := range src {
		if srcMap, ok := v.(map[string]any); ok {
			if dstMap, ok := dst[k].(map[string]any); ok {
				mergeOverlay(dstMap, srcMap)
				continue
			}
			copied := make(map[string]any, len(srcMap))
			mergeOverlay(copied, srcMap)
			dst[k] = copied
			continue
		}
		dst[k] = v
	}
}
