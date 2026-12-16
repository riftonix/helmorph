package mapping

import (
	"maps"
	"slices"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const probeKey = "helmorphprobe"

// BaseProbeSpec describes a synthetic NXS overlay used by the Helm renderer to
// evaluate rendered additive fields (including Go templates) contributed by
// merged base values for one workload section.
type BaseProbeSpec struct {
	Section string
	Kind    string
	Overlay map[string]any
}

// ExtraDeployProbeSpec describes an isolated overlay that renders only a single
// base extraDeploy entry to detect whether conditional templates emit resources.
type ExtraDeployProbeSpec struct {
	Key     string
	Overlay map[string]any
}

var sectionProbeKind = map[string]string{
	"deployments":  "Deployment",
	"statefulSets": "StatefulSet",
	"daemonSets":   "DaemonSet",
	"pods":         "Pod",
	"jobs":         "Job",
	"cronJobs":     "CronJob",
	"hooks":        "Job",
}

// BaseProbeSpecs returns probe overlays for workload sections that may receive
// additive fields from base (via generic or <section>General).
func BaseProbeSpecs(base map[string]any, resources []*unstructured.Unstructured) []BaseProbeSpec {
	if len(base) == 0 {
		return nil
	}
	hasGenericAdditive := baseHasGenericAdditive(base)
	neededSections := map[string]bool{}
	for _, r := range resources {
		if r == nil {
			continue
		}
		rule := ruleForResource(r)
		if rule.subchart != "" {
			continue
		}
		sec := rule.section
		if _, isWorkload := workloadGeneralSection[sec]; !isWorkload {
			continue
		}
		if hasGenericAdditive || baseHasSectionGeneralAdditive(base, sec) {
			neededSections[sec] = true
		}
	}
	if len(neededSections) == 0 {
		return nil
	}

	specs := make([]BaseProbeSpec, 0, len(neededSections))
	for _, sec := range slices.Sorted(maps.Keys(neededSections)) {
		specs = append(specs, BaseProbeSpec{
			Section: sec,
			Kind:    sectionProbeKind[sec],
			Overlay: buildWorkloadProbeOverlay(base, sec),
		})
	}
	return specs
}

func buildWorkloadProbeOverlay(base map[string]any, section string) map[string]any {
	// Disable all existing base resources so only the synthetic probe workload renders.
	cueMu.Lock()
	loaded := compiledRules()
	var disableMap map[string]any
	if loaded.err == nil {
		disableMap, _ = evaluateDisableBase(loaded.root, base, map[string]map[string]bool{}, nil, nil)
	}
	cueMu.Unlock()

	overlay := map[string]any{}
	if disableMap != nil {
		mergeOverlay(overlay, disableMap)
	}

	probeEntry := map[string]any{
		"containers": map[string]any{
			"probe": map[string]any{
				"image":    "probe",
				"imageTag": "1",
			},
		},
	}
	switch section {
	case "deployments", "statefulSets":
		probeEntry["replicas"] = 1
		if gen, ok := base["generic"].(map[string]any); ok {
			if useDef, ok := gen["useDefaultSelectorLabels"].(bool); ok && !useDef {
				probeEntry["extraSelectorLabels"] = map[string]any{"helmorph-probe": "true"}
			}
		}
	case "daemonSets":
		if gen, ok := base["generic"].(map[string]any); ok {
			if useDef, ok := gen["useDefaultSelectorLabels"].(bool); ok && !useDef {
				probeEntry["extraSelectorLabels"] = map[string]any{"helmorph-probe": "true"}
			}
		}
	case "cronJobs":
		probeEntry["schedule"] = "0 0 * * *"
	case "hooks":
		probeEntry["kind"] = "pre-install"
	}

	secMap, ok := overlay[section].(map[string]any)
	if !ok {
		secMap = map[string]any{}
		overlay[section] = secMap
	}
	secMap[probeKey] = probeEntry
	return overlay
}

// ExtractWorkloadAdditive reads rendered additive annotations, podAnnotations,
// env, envFrom, volumes, and volumeMounts from the synthetic probe resource.
func ExtractWorkloadAdditive(spec BaseProbeSpec, rendered []*unstructured.Unstructured) WorkloadAdditive {
	var target *unstructured.Unstructured
	for _, r := range rendered {
		if r.GetKind() == spec.Kind {
			target = r
			break
		}
	}
	if target == nil {
		return WorkloadAdditive{}
	}

	var add WorkloadAdditive
	if anns := target.GetAnnotations(); len(anns) > 0 {
		filtered := map[string]string{}
		for k, v := range anns {
			if spec.Section == "hooks" && (k == "helm.sh/hook" || k == "helm.sh/hook-weight" || k == "helm.sh/hook-delete-policy") {
				continue
			}
			filtered[k] = v
		}
		if len(filtered) > 0 {
			add.Annotations = filtered
		}
	}

	podMeta, podSpec := locatePodMetaAndSpec(target.Object, target.GetKind())
	if podMeta != nil {
		if rawAnns, ok := podMeta["annotations"].(map[string]any); ok && len(rawAnns) > 0 {
			pa := make(map[string]string, len(rawAnns))
			for k, v := range rawAnns {
				if s, ok := v.(string); ok {
					pa[k] = s
				}
			}
			if len(pa) > 0 {
				add.PodAnnotations = pa
			}
		}
	}
	if podSpec == nil {
		return add
	}

	if vols, ok := podSpec["volumes"].([]any); ok {
		add.Volumes = toMapSlice(vols)
	}
	if containers, ok := podSpec["containers"].([]any); ok && len(containers) > 0 {
		if c, ok := containers[0].(map[string]any); ok {
			if envs, ok := c["env"].([]any); ok {
				add.Env = toMapSlice(envs)
			}
			if ef, ok := c["envFrom"].([]any); ok {
				add.EnvFrom = toMapSlice(ef)
			}
			if vms, ok := c["volumeMounts"].([]any); ok {
				add.VolumeMounts = toMapSlice(vms)
			}
		}
	}
	return add
}

// BaseExtraDeployKeys returns the sorted list of non-null keys in base.extraDeploy.
func BaseExtraDeployKeys(base map[string]any) []string {
	raw, ok := base["extraDeploy"].(map[string]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	keys := make([]string, 0, len(raw))
	for k, v := range raw {
		if v != nil {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// ExtraDeployProbeSpecs returns per-key isolation overlays for every non-null
// base.extraDeploy entry so the caller can determine which conditional entries
// actually render resources.
func ExtraDeployProbeSpecs(base map[string]any) []ExtraDeployProbeSpec {
	keys := BaseExtraDeployKeys(base)
	if len(keys) == 0 {
		return nil
	}

	cueMu.Lock()
	loaded := compiledRules()
	cueMu.Unlock()
	if loaded.err != nil {
		return nil
	}

	specs := make([]ExtraDeployProbeSpec, 0, len(keys))
	for _, key := range keys {
		cueMu.Lock()
		disableMap, err := evaluateDisableBase(loaded.root, base, map[string]map[string]bool{
			"extraDeploy": {key: true},
		}, nil, nil)
		cueMu.Unlock()
		if err != nil {
			continue
		}
		specs = append(specs, ExtraDeployProbeSpec{
			Key:     key,
			Overlay: disableMap,
		})
	}
	return specs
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

func baseHasGenericAdditive(base map[string]any) bool {
	gen, ok := base["generic"].(map[string]any)
	if !ok {
		return false
	}
	for _, field := range []string{"annotations", "podAnnotations", "volumes", "extraVolumes", "volumeMounts", "extraVolumeMounts"} {
		if v, exists := gen[field]; exists && !isEmptyAny(v) {
			return true
		}
	}
	return false
}

func baseHasSectionGeneralAdditive(base map[string]any, section string) bool {
	generalKey, ok := workloadGeneralSection[section]
	if !ok {
		return false
	}
	gen, ok := base[generalKey].(map[string]any)
	if !ok {
		return false
	}
	for _, field := range []string{"annotations", "podAnnotations", "env", "envFrom", "volumes", "extraVolumes", "volumeMounts", "extraVolumeMounts"} {
		if v, exists := gen[field]; exists && !isEmptyAny(v) {
			return true
		}
	}
	return false
}

func isEmptyAny(v any) bool {
	if v == nil {
		return true
	}
	switch t := v.(type) {
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	case string:
		return t == ""
	default:
		return false
	}
}

func toMapSlice(items []any) []map[string]any {
	if len(items) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
