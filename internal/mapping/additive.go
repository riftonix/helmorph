package mapping

import (
	"reflect"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// WorkloadAdditive describes rendered additive fields contributed by shared
// base values (generic and <section>General) for one NXS workload section.
type WorkloadAdditive struct {
	Annotations    map[string]string
	PodAnnotations map[string]string
	Env            []map[string]any
	EnvFrom        []map[string]any
	Volumes        []map[string]any
	VolumeMounts   []map[string]any
}

type additiveMatchState struct {
	matchedEnv          bool
	matchedEnvFrom      bool
	matchedVolumes      bool
	matchedVolumeMounts bool
}

var workloadGeneralSection = map[string]string{
	"deployments":  "deploymentsGeneral",
	"statefulSets": "statefulSetsGeneral",
	"daemonSets":   "daemonSetsGeneral",
	"pods":         "podsGeneral",
	"jobs":         "jobsGeneral",
	"cronJobs":     "cronJobsGeneral",
	"hooks":        "hooksGeneral",
}

// subtractWorkloadAdditive removes base-contributed additive annotations, env,
// envFrom, volumes, and volumeMounts from a cleaned workload resource so they
// are not duplicated when merged with --base-values.
func subtractWorkloadAdditive(src *unstructured.Unstructured, add WorkloadAdditive) (*unstructured.Unstructured, additiveMatchState) {
	out := src.DeepCopy()
	var state additiveMatchState

	if len(add.Annotations) > 0 {
		if meta, ok := out.Object["metadata"].(map[string]any); ok {
			subtractStringMap(meta, "annotations", add.Annotations)
		}
	}

	podMeta, podSpec := locatePodMetaAndSpec(out.Object, out.GetKind())
	if podMeta != nil && len(add.PodAnnotations) > 0 {
		subtractStringMap(podMeta, "annotations", add.PodAnnotations)
		if len(podMeta) == 0 {
			deleteEmptyPodMeta(out.Object, out.GetKind())
		}
	}
	if podSpec == nil {
		return out, state
	}

	if len(add.Volumes) > 0 {
		if vols, ok := podSpec["volumes"].([]any); ok {
			remaining, matched := subtractObjectSlice(vols, add.Volumes)
			state.matchedVolumes = matched
			if len(remaining) == 0 {
				delete(podSpec, "volumes")
			} else {
				podSpec["volumes"] = remaining
			}
		}
	}

	for _, cField := range []string{"containers", "initContainers"} {
		containers, ok := podSpec[cField].([]any)
		if !ok {
			continue
		}
		for _, item := range containers {
			c, ok := item.(map[string]any)
			if !ok {
				continue
			}
			// NXS helpers.pod passes $general into helpers.workloads.envs/envsFrom only for main containers.
			if cField == "containers" {
				if len(add.Env) > 0 {
					if envs, ok := c["env"].([]any); ok {
						remaining, matched := subtractObjectSlice(envs, add.Env)
						if matched {
							state.matchedEnv = true
						}
						if len(remaining) == 0 {
							delete(c, "env")
						} else {
							c["env"] = remaining
						}
					}
				}
				if len(add.EnvFrom) > 0 {
					if ef, ok := c["envFrom"].([]any); ok {
						remaining, matched := subtractObjectSlice(ef, add.EnvFrom)
						if matched {
							state.matchedEnvFrom = true
						}
						if len(remaining) == 0 {
							delete(c, "envFrom")
						} else {
							c["envFrom"] = remaining
						}
					}
				}
			}
			if len(add.VolumeMounts) > 0 {
				if vms, ok := c["volumeMounts"].([]any); ok {
					remaining, matched := subtractObjectSlice(vms, add.VolumeMounts)
					if matched {
						state.matchedVolumeMounts = true
					}
					if len(remaining) == 0 {
						delete(c, "volumeMounts")
					} else {
						c["volumeMounts"] = remaining
					}
				}
			}
		}
	}

	return out, state
}

// applyGeneralClearOverrides emits <section>General empty list overrides (for
// example hooksGeneral.envFrom: []) when base defines a non-empty list in
// <section>General and none of the mapped resources in <section> contain it.
func applyGeneralClearOverrides(overlay, base map[string]any, section string, states []additiveMatchState, add WorkloadAdditive) {
	generalKey, ok := workloadGeneralSection[section]
	if !ok || len(states) == 0 {
		return
	}
	baseGeneral, _ := base[generalKey].(map[string]any)
	if len(baseGeneral) == 0 {
		return
	}

	anyMatched := func(check func(additiveMatchState) bool) bool {
		for _, st := range states {
			if check(st) {
				return true
			}
		}
		return false
	}

	setGeneralEmpty := func(field string) {
		gm, ok := overlay[generalKey].(map[string]any)
		if !ok {
			gm = map[string]any{}
			overlay[generalKey] = gm
		}
		gm[field] = []any{}
	}

	if len(add.EnvFrom) > 0 && hasNonEmptySlice(baseGeneral, "envFrom") && !anyMatched(func(s additiveMatchState) bool { return s.matchedEnvFrom }) {
		setGeneralEmpty("envFrom")
	}
	if len(add.Env) > 0 && hasNonEmptySlice(baseGeneral, "env") && !anyMatched(func(s additiveMatchState) bool { return s.matchedEnv }) {
		setGeneralEmpty("env")
	}
	if len(add.Volumes) > 0 && hasNonEmptySlice(baseGeneral, "extraVolumes") && !anyMatched(func(s additiveMatchState) bool { return s.matchedVolumes }) {
		setGeneralEmpty("extraVolumes")
	}
	if len(add.VolumeMounts) > 0 && hasNonEmptySlice(baseGeneral, "volumeMounts") && !anyMatched(func(s additiveMatchState) bool { return s.matchedVolumeMounts }) {
		setGeneralEmpty("volumeMounts")
	}
}

func hasNonEmptySlice(m map[string]any, key string) bool {
	s, ok := m[key].([]any)
	return ok && len(s) > 0
}

func subtractStringMap(parent map[string]any, field string, baseValues map[string]string) {
	m, ok := parent[field].(map[string]any)
	if !ok {
		return
	}
	for k, baseVal := range baseValues {
		if cur, ok := m[k].(string); ok && cur == baseVal {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		delete(parent, field)
	}
}

func subtractObjectSlice(items []any, baseItems []map[string]any) ([]any, bool) {
	if len(items) == 0 || len(baseItems) == 0 {
		return items, false
	}
	consumed := make([]bool, len(baseItems))
	remaining := make([]any, 0, len(items))
	matchedAny := false
	for _, item := range items {
		matched := false
		for i, baseItem := range baseItems {
			if consumed[i] {
				continue
			}
			if reflect.DeepEqual(item, map[string]any(baseItem)) {
				consumed[i] = true
				matched = true
				matchedAny = true
				break
			}
		}
		if !matched {
			remaining = append(remaining, item)
		}
	}
	return remaining, matchedAny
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

func deleteEmptyPodMeta(obj map[string]any, kind string) {
	switch kind {
	case "Pod":
		// Top-level metadata always keeps name.
	case "CronJob":
		if spec, ok := obj["spec"].(map[string]any); ok {
			if jt, ok := spec["jobTemplate"].(map[string]any); ok {
				if js, ok := jt["spec"].(map[string]any); ok {
					if tmpl, ok := js["template"].(map[string]any); ok {
						delete(tmpl, "metadata")
					}
				}
			}
		}
	default:
		if spec, ok := obj["spec"].(map[string]any); ok {
			if tmpl, ok := spec["template"].(map[string]any); ok {
				delete(tmpl, "metadata")
			}
		}
	}
}
