package manifest

import (
	"math"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

var runtimeMetadataFields = []string{
	"uid",
	"resourceVersion",
	"generation",
	"creationTimestamp",
	"managedFields",
	"selfLink",
}

var runtimeAnnotations = []string{
	"deployment.kubernetes.io/revision",
	"kubectl.kubernetes.io/last-applied-configuration",
	"meta.helm.sh/release-name",
	"meta.helm.sh/release-namespace",
}

var nxsManagedLabels = []string{
	"app.kubernetes.io/name",
	"app.kubernetes.io/instance",
	"helm.sh/chart",
	"app.kubernetes.io/managed-by",
	"app.kubernetes.io/version",
}

var clusterScopedKinds = map[string]struct{}{
	"ClusterRole":                    {},
	"ClusterRoleBinding":             {},
	"CustomResourceDefinition":       {},
	"IngressClass":                   {},
	"MutatingWebhookConfiguration":   {},
	"Namespace":                      {},
	"Node":                           {},
	"PersistentVolume":               {},
	"PriorityClass":                  {},
	"StorageClass":                   {},
	"ValidatingWebhookConfiguration": {},
}

// IsClusterScoped reports whether a Kubernetes Kind is cluster-scoped.
func IsClusterScoped(kind string) bool {
	_, ok := clusterScopedKinds[kind]
	return ok
}

// NormalizeResource returns a deep-copied, normalized version of src suitable
// for cross-chart migration and render verification. Selectors are never
// modified by label normalization.
func NormalizeResource(src *unstructured.Unstructured, renderNamespace string) *unstructured.Unstructured {
	if src == nil {
		return nil
	}
	if renderNamespace == "" {
		renderNamespace = metav1.NamespaceDefault
	}

	out := src.DeepCopy()
	if out.Object == nil {
		return out
	}

	out.Object = canonicalizeMap(out.Object)

	// Strip top-level status.
	delete(out.Object, "status")

	kind := out.GetKind()
	apiVersion := out.GetAPIVersion()
	resourceName := out.GetName()

	// Normalize top-level metadata.
	if meta, ok := out.Object["metadata"].(map[string]any); ok {
		for _, field := range runtimeMetadataFields {
			delete(meta, field)
		}
		deleteEmptySlice(meta, "finalizers")
		normalizeNamespace(meta, kind, renderNamespace)
		stripMapKeys(meta, "annotations", runtimeAnnotations)
		stripMapKeys(meta, "labels", nxsManagedLabels)
		deleteEmptyMap(meta, "annotations")
		deleteEmptyMap(meta, "labels")
	}

	// Normalize kind-specific defaults and pod specs.
	parentNamespace := out.GetNamespace()
	switch {
	case apiVersion == "apps/v1" && kind == "Deployment":
		normalizeDeployment(out.Object, parentNamespace, renderNamespace)
	case apiVersion == "apps/v1" && (kind == "StatefulSet" || kind == "DaemonSet" || kind == "ReplicaSet"):
		normalizeWorkloadTemplate(out.Object, "", parentNamespace, renderNamespace)
	case apiVersion == "v1" && kind == "Pod":
		if spec, ok := out.Object["spec"].(map[string]any); ok {
			normalizePodSpec(spec)
		}
	case apiVersion == "batch/v1" && kind == "Job":
		normalizeWorkloadTemplate(out.Object, resourceName, parentNamespace, renderNamespace)
	case apiVersion == "batch/v1" && kind == "CronJob":
		normalizeCronJob(out.Object, resourceName, parentNamespace, renderNamespace)
	case apiVersion == "v1" && kind == "Service":
		normalizeService(out.Object)
	case apiVersion == "networking.k8s.io/v1" && kind == "Ingress":
		normalizeIngress(out.Object)
	case apiVersion == "v1" && (kind == "ConfigMap" || kind == "Secret"):
		deleteEmptyMap(out.Object, "data")
		deleteEmptyMap(out.Object, "binaryData")
	}

	return out
}

func normalizeNamespace(meta map[string]any, kind, renderNamespace string) {
	rawNS, exists := meta["namespace"]
	if !exists {
		return
	}
	ns, isString := rawNS.(string)
	if rawNS == nil || (isString && ns == "") {
		delete(meta, "namespace")
		return
	}
	if !IsClusterScoped(kind) && isString && ns == renderNamespace {
		delete(meta, "namespace")
	}
}

func normalizeRedundantNamespace(meta map[string]any, renderNamespace string) {
	rawNS, exists := meta["namespace"]
	if !exists {
		return
	}
	ns, isString := rawNS.(string)
	if rawNS == nil || (isString && (ns == "" || ns == renderNamespace)) {
		delete(meta, "namespace")
	}
}

func normalizeDeployment(obj map[string]any, parentNamespace, renderNamespace string) {
	spec, ok := obj["spec"].(map[string]any)
	if !ok {
		return
	}
	if v, ok := spec["progressDeadlineSeconds"].(int64); ok && v == 600 {
		delete(spec, "progressDeadlineSeconds")
	}
	normalizeWorkloadTemplate(obj, "", parentNamespace, renderNamespace)
}

func normalizeCronJob(obj map[string]any, resourceName, parentNamespace, renderNamespace string) {
	spec, ok := obj["spec"].(map[string]any)
	if !ok {
		return
	}
	jobTemplate, ok := spec["jobTemplate"].(map[string]any)
	if !ok {
		return
	}
	if meta, ok := jobTemplate["metadata"].(map[string]any); ok {
		if parentNamespace == "" {
			normalizeRedundantNamespace(meta, renderNamespace)
		}
		deleteEmptyMap(meta, "labels")
		deleteEmptyMap(meta, "annotations")
		if len(meta) == 0 {
			delete(jobTemplate, "metadata")
		}
	}
	normalizeWorkloadTemplate(jobTemplate, resourceName, parentNamespace, renderNamespace)
}

func normalizeWorkloadTemplate(parent map[string]any, defaultPodName, parentNamespace, renderNamespace string) {
	spec, ok := parent["spec"].(map[string]any)
	if !ok {
		return
	}
	template, ok := spec["template"].(map[string]any)
	if !ok {
		return
	}
	if meta, ok := template["metadata"].(map[string]any); ok {
		if parentNamespace == "" {
			normalizeRedundantNamespace(meta, renderNamespace)
		}
		stripMapKeys(meta, "labels", nxsManagedLabels)
		deleteEmptyMap(meta, "labels")
		deleteEmptyMap(meta, "annotations")
		if defaultPodName != "" {
			if name, ok := meta["name"].(string); ok && name == defaultPodName {
				delete(meta, "name")
			}
		}
		if len(meta) == 0 {
			delete(template, "metadata")
		}
	}
	if podSpec, ok := template["spec"].(map[string]any); ok {
		normalizePodSpec(podSpec)
	}
}

func normalizePodSpec(podSpec map[string]any) {
	deleteEmptySlice(podSpec, "volumes")
	for _, field := range []string{"containers", "initContainers"} {
		containers, ok := podSpec[field].([]any)
		if !ok {
			continue
		}
		for _, item := range containers {
			c, ok := item.(map[string]any)
			if !ok {
				continue
			}
			deleteEmptySlice(c, "volumeMounts")
			deleteEmptySlice(c, "env")
			deleteEmptySlice(c, "envFrom")
			if policy, ok := c["imagePullPolicy"].(string); ok && policy == "IfNotPresent" {
				delete(c, "imagePullPolicy")
			}
		}
	}
}

func normalizeService(obj map[string]any) {
	spec, ok := obj["spec"].(map[string]any)
	if !ok {
		return
	}
	ports, ok := spec["ports"].([]any)
	if !ok {
		return
	}
	for _, item := range ports {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if proto, ok := p["protocol"].(string); ok && proto == "TCP" {
			delete(p, "protocol")
		}
	}
}

func normalizeIngress(obj map[string]any) {
	spec, ok := obj["spec"].(map[string]any)
	if !ok {
		return
	}
	rules, ok := spec["rules"].([]any)
	if !ok {
		return
	}
	for _, ruleItem := range rules {
		rule, ok := ruleItem.(map[string]any)
		if !ok {
			continue
		}
		httpObj, ok := rule["http"].(map[string]any)
		if !ok {
			continue
		}
		paths, ok := httpObj["paths"].([]any)
		if !ok {
			continue
		}
		for _, pathItem := range paths {
			p, ok := pathItem.(map[string]any)
			if !ok {
				continue
			}
			if pt, ok := p["pathType"].(string); ok && pt == "Prefix" {
				delete(p, "pathType")
			}
		}
	}
}

func stripMapKeys(parent map[string]any, field string, keys []string) {
	m, ok := parent[field].(map[string]any)
	if !ok {
		return
	}
	for _, key := range keys {
		delete(m, key)
	}
}

func deleteEmptyMap(parent map[string]any, field string) {
	raw, exists := parent[field]
	if !exists {
		return
	}
	if raw == nil {
		delete(parent, field)
		return
	}
	if m, ok := raw.(map[string]any); ok && len(m) == 0 {
		delete(parent, field)
	}
}

func deleteEmptySlice(parent map[string]any, field string) {
	raw, exists := parent[field]
	if !exists {
		return
	}
	if raw == nil {
		delete(parent, field)
		return
	}
	if s, ok := raw.([]any); ok && len(s) == 0 {
		delete(parent, field)
	}
}

// CanonicalizeValue returns a deep-copied, numerically canonicalized version of v
// matching NormalizeResource's numeric normalization without mutating v.
func CanonicalizeValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, item := range typed {
			out[k] = CanonicalizeValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = CanonicalizeValue(item)
		}
		return out
	default:
		return canonicalizeScalar(v)
	}
}

func canonicalizeMap(m map[string]any) map[string]any {
	for k, v := range m {
		m[k] = canonicalizeValue(v)
	}
	return m
}

func canonicalizeValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return canonicalizeMap(typed)
	case []any:
		for i, item := range typed {
			typed[i] = canonicalizeValue(item)
		}
		return typed
	default:
		return canonicalizeScalar(v)
	}
}

func canonicalizeScalar(v any) any {
	switch typed := v.(type) {
	case int:
		return int64(typed)
	case int32:
		return int64(typed)
	case uint:
		if uint64(typed) <= math.MaxInt64 {
			return int64(typed)
		}
		return typed
	case uint32:
		return int64(typed)
	case uint64:
		if typed <= math.MaxInt64 {
			return int64(typed)
		}
		return typed
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed && typed >= math.MinInt64 && typed <= float64(math.MaxInt64) {
			// Guard against float64 precision loss near MaxInt64.
			if int64(typed) == math.MaxInt64 && typed > float64(math.MaxInt64-1024) {
				return typed
			}
			return int64(typed)
		}
		return typed
	default:
		return v
	}
}
