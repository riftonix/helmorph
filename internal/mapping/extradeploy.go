package mapping

import (
	"fmt"
	"strings"

	"github.com/riftonix/helmorph/internal/manifest"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// BaselineOptions configures guaranteed-valid extraDeploy baseline construction.
type BaselineOptions struct {
	RenderNamespace string
	Base            map[string]any
}

// BuildExtraDeployBaseline places every non-nil input resource into extraDeploy
// and disables all non-null base resources via #DisableBase without synthetic probes.
func BuildExtraDeployBaseline(resources []*unstructured.Unstructured, opts BaselineOptions) (*MapResult, error) {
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

	overlay := map[string]any{}
	mappedKeys := map[string]map[string]bool{}
	decisions := make([]ResourceDecision, 0, len(resources))

	usedExtraKeys := map[string]bool{}
	if baseExtra, ok := base["extraDeploy"].(map[string]any); ok {
		for k := range baseExtra {
			usedExtraKeys[k] = true
		}
	}

	extraEntries := map[string]any{}
	for _, raw := range resources {
		if raw == nil {
			continue
		}
		norm := manifest.NormalizeResource(raw, opts.RenderNamespace)
		key := manifest.KeyOf(norm)
		eKey := extraDeployKey(raw, opts.RenderNamespace, usedExtraKeys)
		extraEntries[eKey] = prepareExtraDeploy(raw, opts.RenderNamespace)
		if mappedKeys["extraDeploy"] == nil {
			mappedKeys["extraDeploy"] = map[string]bool{}
		}
		mappedKeys["extraDeploy"][eKey] = true
		decisions = append(decisions, ResourceDecision{
			Key:        key,
			Identity:   manifest.FormatIdentity(key, opts.RenderNamespace),
			Section:    "extraDeploy",
			EntryKey:   eKey,
			IsFallback: true,
		})
	}
	if len(extraEntries) > 0 {
		overlay["extraDeploy"] = extraEntries
	}

	disableMap, err := evaluateDisableBase(loaded.root, base, mappedKeys, nil, nil)
	if err != nil {
		return nil, err
	}
	mergeOverlay(overlay, disableMap)

	return &MapResult{
		Overlay:   overlay,
		Decisions: decisions,
	}, nil
}

var helmTemplateEscaper = strings.NewReplacer(
	"{{", `{{ "{{" }}`,
	"}}", `{{ "}}" }}`,
)

var extraDeployRuntimeMetadata = []string{
	"uid",
	"resourceVersion",
	"generation",
	"creationTimestamp",
	"managedFields",
	"selfLink",
}

var extraDeployRuntimeAnnotations = []string{
	"deployment.kubernetes.io/revision",
	"kubectl.kubernetes.io/last-applied-configuration",
	"meta.helm.sh/release-name",
	"meta.helm.sh/release-namespace",
}

// prepareExtraDeploy cleans runtime cluster fields, applies portable namespace
// handling (stripping release-scoped metadata.namespace while preserving
// cross-namespace targets), and escapes Go template delimiters for Helm tpl.
func prepareExtraDeploy(src *unstructured.Unstructured, renderNamespace string) map[string]any {
	if renderNamespace == "" {
		renderNamespace = metav1.NamespaceDefault
	}
	copyObj := src.DeepCopy().Object
	delete(copyObj, "status")

	if meta, ok := copyObj["metadata"].(map[string]any); ok {
		for _, f := range extraDeployRuntimeMetadata {
			delete(meta, f)
		}
		if rawFin, exists := meta["finalizers"]; exists {
			if fin, ok := rawFin.([]any); rawFin == nil || (ok && len(fin) == 0) {
				delete(meta, "finalizers")
			}
		}
		if rawAnns, exists := meta["annotations"]; exists {
			if rawAnns == nil {
				delete(meta, "annotations")
			} else if anns, ok := rawAnns.(map[string]any); ok {
				for _, key := range extraDeployRuntimeAnnotations {
					delete(anns, key)
				}
				if len(anns) == 0 {
					delete(meta, "annotations")
				}
			}
		}
		if rawLabels, exists := meta["labels"]; exists {
			if labels, ok := rawLabels.(map[string]any); rawLabels == nil || (ok && len(labels) == 0) {
				delete(meta, "labels")
			}
		}
		if rawNS, exists := meta["namespace"]; exists {
			ns, isStr := rawNS.(string)
			if rawNS == nil || (isStr && (ns == "" || (!manifest.IsClusterScoped(src.GetKind()) && ns == renderNamespace))) {
				delete(meta, "namespace")
			}
		}
	}

	escaped := escapeHelmTemplates(copyObj)
	return escaped.(map[string]any)
}

func escapeHelmTemplates(v any) any {
	switch typed := v.(type) {
	case string:
		if strings.Contains(typed, "{{") || strings.Contains(typed, "}}") {
			return helmTemplateEscaper.Replace(typed)
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			ek := k
			if strings.Contains(k, "{{") || strings.Contains(k, "}}") {
				ek = helmTemplateEscaper.Replace(k)
			}
			out[ek] = escapeHelmTemplates(val)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = escapeHelmTemplates(item)
		}
		return out
	default:
		return v
	}
}

func extraDeployKey(src *unstructured.Unstructured, renderNamespace string, used map[string]bool) string {
	kind := sanitizeKeyPart(strings.ToLower(src.GetKind()))
	if kind == "" {
		kind = "resource"
	}
	name := sanitizeKeyPart(strings.ToLower(src.GetName()))
	if name == "" {
		name = "unnamed"
	}
	baseKey := kind + "-" + name
	ns := src.GetNamespace()
	if ns != "" && ns != renderNamespace && !manifest.IsClusterScoped(src.GetKind()) {
		baseKey += "-" + sanitizeKeyPart(strings.ToLower(ns))
	}
	candidate := baseKey
	for i := 2; used[candidate]; i++ {
		candidate = fmt.Sprintf("%s-%d", baseKey, i)
	}
	used[candidate] = true
	return candidate
}

func sanitizeKeyPart(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
