package helmorph

import (
	"context"
	"fmt"
	"io"

	"github.com/riftonix/helmorph/internal/input"
	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/mapping"
	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/riftonix/helmorph/internal/optimizer"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// ConvertOptions configures multi-resource NXS conversion.
type ConvertOptions struct {
	Source      ocichart.Source
	Manifest    []byte
	ReleaseName string
	Namespace   string
	BaseValues  [][]byte
	Strict      bool
	Diagnostics io.Writer
}

// Convert generates verified NXS overlay values for all resources in opts.Manifest.
// Resources unsupported by the pinned NXS chart or failing render verification automatically
// fall back to extraDeploy unless opts.Strict is true.
func Convert(ctx context.Context, loader *ocichart.Loader, opts ConvertOptions) ([]byte, error) {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return nil, err
	}
	parsed, err := input.Parse(opts.Manifest)
	if err != nil {
		return nil, err
	}
	releaseName, inferred, err := input.ResolveReleaseName(opts.ReleaseName, parsed)
	if err != nil {
		return nil, err
	}
	if inferred && opts.Diagnostics != nil {
		fmt.Fprintf(opts.Diagnostics, "helmorph: inferred --release-name=%s\n", releaseName)
	}
	renderNamespace, err := input.ResolveRenderNamespace(opts.Namespace, parsed)
	if err != nil {
		return nil, err
	}

	baseLayers, err := parseBaseValues(opts.BaseValues)
	if err != nil {
		return nil, err
	}
	mergedBase := mergeValueMaps(baseLayers...)

	forceExtraDeploy := map[manifest.ResourceKey]string{}
	mapOpts := mapping.MapOptions{
		ReleaseName:      releaseName,
		RenderNamespace:  renderNamespace,
		Base:             mergedBase,
		ForceExtraDeploy: forceExtraDeploy,
		Strict:           opts.Strict,
	}
	if len(opts.BaseValues) > 0 {
		probeBase(loaded, parsed.Resources, &mapOpts)
	}
	maxIterations := len(parsed.Resources) + 2

	var result *mapping.MapResult
	for iter := 0; iter < maxIterations; iter++ {
		var report *manifest.VerifyReport
		var renderErr error
		result, err = mapping.MapResources(parsed.Resources, mapOpts)
		if err == nil {
			report, renderErr = renderAndVerifySet(loaded, mergeValueMaps(mergedBase, result.Overlay), parsed.Resources, releaseName, renderNamespace)
			if renderErr == nil && report.OK() {
				break
			}
		}

		if iter == 0 {
			if candidate := trySelectorNameOverride(loaded, parsed.Resources, mapOpts); candidate != nil {
				result = candidate
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("convert: %w", err)
		}
		if renderErr != nil {
			if opts.Strict {
				return nil, renderErr
			}
			added := isolateRenderFailures(loaded, mergedBase, parsed.Resources, result.Decisions, forceExtraDeploy, releaseName, renderNamespace, renderErr)
			if !added {
				return nil, renderErr
			}
			continue
		}

		if opts.Strict {
			return nil, report.Err()
		}

		added := recordMismatchedFallbacks(result.Decisions, report, forceExtraDeploy)
		if !added {
			return nil, report.Err()
		}
	}

	overlay := result.Overlay
	finalReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, overlay), parsed.Resources, releaseName, renderNamespace)
	if err != nil {
		return nil, err
	}
	if !finalReport.OK() {
		return nil, finalReport.Err()
	}

	if len(opts.BaseValues) > 0 {
		optCtx := newOptimizerContext(loaded, mergedBase, parsed.Resources, releaseName, renderNamespace)
		optState, err := optimizer.Run(optCtx, optimizer.State{Overlay: overlay}, optimizer.PrunePass{})
		if err != nil {
			return nil, err
		}
		overlay = optState.Overlay
		prunedReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, overlay), parsed.Resources, releaseName, renderNamespace)
		if err != nil {
			return nil, err
		}
		if !prunedReport.OK() {
			return nil, prunedReport.Err()
		}
	}

	if opts.Diagnostics != nil {
		for _, d := range result.Decisions {
			if d.IsFallback {
				fmt.Fprintf(opts.Diagnostics, "helmorph: fallback to %s.%s for %s: %s\n", d.Section, d.EntryKey, d.Identity, d.Reason)
			}
		}
	}

	output, err := yaml.Marshal(overlay)
	if err != nil {
		return nil, fmt.Errorf("serialize values: %w", err)
	}
	return output, nil
}

func newOptimizerContext(loaded *chart.Chart, mergedBase map[string]any, targets []*unstructured.Unstructured, releaseName, renderNamespace string) optimizer.Context {
	probeNamespace := renderNamespace
	if probeNamespace == "" && len(targets) > 0 {
		probeNamespace = targets[0].GetNamespace()
	}
	if probeNamespace == "" {
		probeNamespace = "default"
	}
	return optimizer.Context{
		Base:  mergedBase,
		Copy:  deepCopyMap,
		Merge: mergeValueMaps,
		Render: func(values map[string]any) ([]byte, error) {
			return renderMap(loaded, values, releaseName, probeNamespace)
		},
		Verify: func(values map[string]any) bool {
			report, err := renderAndVerifySet(loaded, values, targets, releaseName, renderNamespace)
			return err == nil && report.OK()
		},
	}
}

// Try once before fallback. A failed guess must leave the original diagnostics
// and the user-supplied base used for pruning unchanged.
func trySelectorNameOverride(loaded *chart.Chart, resources []*unstructured.Unstructured, opts mapping.MapOptions) *mapping.MapResult {
	name := mapping.SelectorNameOverride(resources, opts)
	if name == "" {
		return nil
	}
	base := opts.Base
	opts.Base = mergeValueMaps(base, map[string]any{"nameOverride": name})
	// Base templates may depend on the new name, as may native resource keys.
	probeBase(loaded, resources, &opts)
	candidate, err := mapping.MapResources(resources, opts)
	if err != nil {
		return nil
	}
	candidate.Overlay["nameOverride"] = name
	report, err := renderAndVerifySet(loaded, mergeValueMaps(base, candidate.Overlay), resources, opts.ReleaseName, opts.RenderNamespace)
	if err != nil || !report.OK() {
		return nil
	}
	return candidate
}

func probeBase(loaded *chart.Chart, resources []*unstructured.Unstructured, opts *mapping.MapOptions) {
	opts.BaseAdditive = probeBaseAdditive(loaded, opts.Base, resources, opts.ReleaseName, opts.RenderNamespace)
	opts.ActiveBaseExtraDeploy = probeActiveBaseExtraDeploy(loaded, opts.Base, opts.ReleaseName, opts.RenderNamespace)
}

func probeBaseAdditive(loaded *chart.Chart, mergedBase map[string]any, resources []*unstructured.Unstructured, releaseName, renderNamespace string) map[string]mapping.WorkloadAdditive {
	specs := mapping.BaseProbeSpecs(mergedBase, resources)
	if len(specs) == 0 {
		return nil
	}
	out := map[string]mapping.WorkloadAdditive{}
	for _, spec := range specs {
		renderedYAML, err := renderMap(loaded, mergeValueMaps(mergedBase, spec.Overlay), releaseName, renderNamespace)
		if err != nil {
			continue
		}
		decoded, err := manifest.Decode(renderedYAML)
		if err != nil {
			continue
		}
		add := mapping.ExtractWorkloadAdditive(spec, decoded)
		if len(add.Annotations) > 0 || len(add.PodAnnotations) > 0 || len(add.Env) > 0 || len(add.EnvFrom) > 0 || len(add.Volumes) > 0 || len(add.VolumeMounts) > 0 {
			out[spec.Section] = add
		}
	}
	return out
}

func probeActiveBaseExtraDeploy(loaded *chart.Chart, mergedBase map[string]any, releaseName, renderNamespace string) map[string]bool {
	keys := mapping.BaseExtraDeployKeys(mergedBase)
	if len(keys) == 0 {
		return nil
	}
	// Fast path: if mergedBase renders zero resources at all, no base extraDeploy entry is active.
	if baseYAML, err := renderMap(loaded, mergedBase, releaseName, renderNamespace); err == nil {
		if decoded, err := manifest.Decode(baseYAML); err == nil && len(decoded) == 0 {
			return map[string]bool{}
		}
	}

	active := map[string]bool{}
	for _, spec := range mapping.ExtraDeployProbeSpecs(mergedBase) {
		renderedYAML, err := renderMap(loaded, mergeValueMaps(mergedBase, spec.Overlay), releaseName, renderNamespace)
		if err != nil {
			// Conservatively treat unrenderable probes as active so disable.cue nullifies them if needed.
			active[spec.Key] = true
			continue
		}
		decoded, err := manifest.Decode(renderedYAML)
		if err != nil || len(decoded) > 0 {
			active[spec.Key] = true
		}
	}
	return active
}

func recordMismatchedFallbacks(decisions []mapping.ResourceDecision, report *manifest.VerifyReport, forceExtraDeploy map[manifest.ResourceKey]string) bool {
	nativeKeys := map[manifest.ResourceKey]bool{}
	for _, d := range decisions {
		if !d.IsFallback {
			nativeKeys[d.Key] = true
		}
	}

	added := false
	for _, m := range report.Mismatches {
		switch m.Kind {
		case manifest.MismatchDiff, manifest.MismatchMissing, manifest.MismatchDuplicate:
			if nativeKeys[m.Key] {
				if _, exists := forceExtraDeploy[m.Key]; !exists {
					forceExtraDeploy[m.Key] = m.String()
					added = true
				}
			}
		case manifest.MismatchUnexpected:
			for _, owner := range mapping.OwningResourceKeys(decisions, m.Key) {
				if _, exists := forceExtraDeploy[owner]; !exists {
					forceExtraDeploy[owner] = m.String()
					added = true
				}
			}
		}
	}
	return added
}

func isolateRenderFailures(
	loaded *chart.Chart,
	mergedBase map[string]any,
	resources []*unstructured.Unstructured,
	decisions []mapping.ResourceDecision,
	forceExtraDeploy map[manifest.ResourceKey]string,
	releaseName, renderNamespace string,
	combinedErr error,
) bool {
	added := false
	for _, d := range decisions {
		if d.IsFallback {
			continue
		}
		if _, exists := forceExtraDeploy[d.Key]; exists {
			continue
		}
		// Test rendering with only this single resource mapped natively.
		var single *unstructured.Unstructured
		for _, r := range resources {
			if manifest.KeyOf(manifest.NormalizeResource(r, renderNamespace)) == d.Key {
				single = r
				break
			}
		}
		if single == nil {
			continue
		}
		probeRes, err := mapping.MapResources([]*unstructured.Unstructured{single}, mapping.MapOptions{
			ReleaseName:     releaseName,
			RenderNamespace: renderNamespace,
			Base:            mergedBase,
		})
		if err != nil {
			forceExtraDeploy[d.Key] = err.Error()
			added = true
			continue
		}
		if _, err := renderMap(loaded, mergeValueMaps(mergedBase, probeRes.Overlay), releaseName, renderNamespace); err != nil {
			forceExtraDeploy[d.Key] = err.Error()
			added = true
		}
	}
	if added {
		return true
	}
	// If no individual resource failed alone (cross-resource conflict), fall back the first remaining native resource.
	for _, d := range decisions {
		if !d.IsFallback {
			if _, exists := forceExtraDeploy[d.Key]; !exists {
				forceExtraDeploy[d.Key] = combinedErr.Error()
				return true
			}
		}
	}
	return false
}
