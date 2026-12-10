package helmorph

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	helmReleaseNameAnnotation      = "meta.helm.sh/release-name"
	helmReleaseNamespaceAnnotation = "meta.helm.sh/release-namespace"
	appInstanceLabel               = "app.kubernetes.io/instance"
)

// ParsedInput holds Kubernetes resources and optional Helm release metadata
// extracted from either a `helm get all` dump or plain multi-document YAML.
type ParsedInput struct {
	IsHelmGetAll bool
	ReleaseName  string
	Namespace    string
	Resources    []*unstructured.Unstructured
}

// ParseInput detects whether raw is a `helm get all` dump or plain YAML,
// extracts any release metadata, and decodes all Kubernetes resources.
func ParseInput(raw []byte) (*ParsedInput, error) {
	normalized := normalizeLineEndings(raw)
	if looksLikeHelmGetAll(normalized) {
		return parseHelmGetAll(normalized)
	}
	resources, err := DecodeResources(normalized)
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(resources) == 0 {
		return nil, errors.New("input contains no resources")
	}
	return &ParsedInput{
		Resources: resources,
	}, nil
}

func normalizeLineEndings(raw []byte) []byte {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return bytes.ReplaceAll(trimmed, []byte("\r\n"), []byte("\n"))
}

func looksLikeHelmGetAll(raw []byte) bool {
	lines := strings.Split(string(raw), "\n")
	foundName := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !foundName {
			val, ok := parseHelmHeaderField(line, "NAME:")
			if !ok || val == "" {
				return false
			}
			foundName = true
			continue
		}
		if isHelmManifestSection(line) || isHelmHooksSection(line) {
			return true
		}
	}
	return false
}

func parseHelmHeaderField(line, prefix string) (string, bool) {
	if !strings.HasPrefix(line, prefix) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(line, prefix)), true
}

func isHelmSectionHeading(line, heading string) bool {
	if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
		return false
	}
	return strings.TrimRight(line, " \t") == heading
}

func isHelmManifestSection(line string) bool {
	return isHelmSectionHeading(line, "MANIFEST:")
}

func isHelmHooksSection(line string) bool {
	return isHelmSectionHeading(line, "HOOKS:")
}

func isHelmIgnoredSection(line string) bool {
	return isHelmSectionHeading(line, "USER-SUPPLIED VALUES:") ||
		isHelmSectionHeading(line, "COMPUTED VALUES:") ||
		isHelmSectionHeading(line, "NOTES:")
}

func parseHelmGetAll(raw []byte) (*ParsedInput, error) {
	type section int
	const (
		sectionHeader section = iota
		sectionSkip
		sectionHooks
		sectionManifest
	)

	var (
		parsed      = &ParsedInput{IsHelmGetAll: true}
		cur         = sectionHeader
		hooksBuf    strings.Builder
		manifestBuf strings.Builder
	)

	for _, line := range strings.Split(string(raw), "\n") {
		switch {
		case isHelmHooksSection(line):
			cur = sectionHooks
			continue
		case isHelmManifestSection(line):
			cur = sectionManifest
			continue
		case isHelmIgnoredSection(line):
			cur = sectionSkip
			continue
		}

		switch cur {
		case sectionHeader:
			if parsed.ReleaseName == "" {
				if val, ok := parseHelmHeaderField(line, "NAME:"); ok {
					parsed.ReleaseName = val
				}
			}
			if parsed.Namespace == "" {
				if val, ok := parseHelmHeaderField(line, "NAMESPACE:"); ok {
					parsed.Namespace = val
				}
			}
		case sectionHooks:
			hooksBuf.WriteString(line)
			hooksBuf.WriteByte('\n')
		case sectionManifest:
			manifestBuf.WriteString(line)
			manifestBuf.WriteByte('\n')
		case sectionSkip:
			// Ignore USER-SUPPLIED VALUES, COMPUTED VALUES, and NOTES.
		}
	}

	var combined bytes.Buffer
	if hooks := strings.TrimSpace(hooksBuf.String()); hooks != "" {
		combined.WriteString(hooks)
		combined.WriteByte('\n')
	}
	if manifest := strings.TrimSpace(manifestBuf.String()); manifest != "" {
		if combined.Len() > 0 {
			combined.WriteString("---\n")
		}
		combined.WriteString(manifest)
		combined.WriteByte('\n')
	}

	resources, err := DecodeResources(combined.Bytes())
	if err != nil {
		return nil, fmt.Errorf("read helm get all input: %w", err)
	}
	if len(resources) == 0 {
		return nil, errors.New("input contains no resources")
	}
	parsed.Resources = resources
	return parsed, nil
}

// ResolveReleaseName resolves the Helm release name using the configured
// precedence: explicit flag -> `helm get all` NAME header -> unambiguous
// `meta.helm.sh/release-name` annotation -> unambiguous
// `app.kubernetes.io/instance` label.
func ResolveReleaseName(explicit string, parsed *ParsedInput) (string, bool, error) {
	if explicit != "" {
		return explicit, false, nil
	}
	if parsed == nil {
		return "", false, errors.New("could not infer release name: input is empty; pass --release-name")
	}
	if parsed.ReleaseName != "" {
		return parsed.ReleaseName, true, nil
	}

	if values := collectAnnotationValues(parsed.Resources, helmReleaseNameAnnotation); len(values) > 0 {
		if len(values) == 1 {
			return values[0], true, nil
		}
		return "", false, fmt.Errorf("conflicting %s annotations (%s); pass --release-name explicitly",
			helmReleaseNameAnnotation, strings.Join(values, ", "))
	}

	if values := collectLabelValues(parsed.Resources, appInstanceLabel); len(values) > 0 {
		if len(values) == 1 {
			return values[0], true, nil
		}
		return "", false, fmt.Errorf("conflicting %s labels (%s); pass --release-name explicitly",
			appInstanceLabel, strings.Join(values, ", "))
	}

	return "", false, errors.New("could not infer release name from input; pass --release-name")
}

// ResolveRenderNamespace resolves the internal Helm render namespace using:
// explicit flag -> `helm get all` NAMESPACE header -> unambiguous
// `meta.helm.sh/release-namespace` annotation -> unambiguous resource
// `metadata.namespace` -> `default`.
func ResolveRenderNamespace(explicit string, parsed *ParsedInput) (string, error) {
	if parsed != nil {
		for _, resource := range parsed.Resources {
			if err := validateNamespaceField(resource); err != nil {
				return "", err
			}
		}
	}
	if explicit != "" {
		return explicit, nil
	}
	if parsed == nil {
		return metav1.NamespaceDefault, nil
	}
	if parsed.Namespace != "" {
		return parsed.Namespace, nil
	}
	if values := collectAnnotationValues(parsed.Resources, helmReleaseNamespaceAnnotation); len(values) == 1 {
		return values[0], nil
	}
	if values := collectResourceNamespaces(parsed.Resources); len(values) == 1 {
		return values[0], nil
	}
	return metav1.NamespaceDefault, nil
}

func validateNamespaceField(resource *unstructured.Unstructured) error {
	rawNamespace, _, err := unstructured.NestedFieldNoCopy(resource.Object, "metadata", "namespace")
	if err != nil {
		return fmt.Errorf("read metadata.namespace: %w", err)
	}
	if rawNamespace != nil {
		if _, ok := rawNamespace.(string); !ok {
			return fmt.Errorf("metadata.namespace must be a string, got %T", rawNamespace)
		}
	}
	return nil
}

func collectAnnotationValues(resources []*unstructured.Unstructured, key string) []string {
	seen := map[string]struct{}{}
	for _, r := range resources {
		if v := strings.TrimSpace(r.GetAnnotations()[key]); v != "" {
			seen[v] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

func collectLabelValues(resources []*unstructured.Unstructured, key string) []string {
	seen := map[string]struct{}{}
	for _, r := range resources {
		if v := strings.TrimSpace(r.GetLabels()[key]); v != "" {
			seen[v] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

func collectResourceNamespaces(resources []*unstructured.Unstructured) []string {
	seen := map[string]struct{}{}
	for _, r := range resources {
		if ns := strings.TrimSpace(r.GetNamespace()); ns != "" {
			seen[ns] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

func sortedKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
