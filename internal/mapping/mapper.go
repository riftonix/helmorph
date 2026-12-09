package mapping

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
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

// MapDeployment maps one apps/v1 Deployment into an NXS overlay values map
// using embedded CUE rules, deriving the resource key from releaseName and base
// and disabling extraneous resources inherited from base.
func MapDeployment(input *unstructured.Unstructured, releaseName string, base map[string]any) (map[string]any, error) {
	if input == nil {
		return nil, errors.New("input Deployment is nil")
	}
	if releaseName == "" {
		return nil, errors.New("releaseName is required")
	}
	if base == nil {
		base = map[string]any{}
	}

	cueMu.Lock()
	defer cueMu.Unlock()

	loaded := compiledRules()
	if loaded.err != nil {
		return nil, loaded.err
	}

	program := loaded.val.FillPath(cue.ParsePath("input"), input.Object)
	if err := program.Err(); err != nil {
		return nil, fmt.Errorf("apply CUE input: %w", err)
	}
	program = program.FillPath(cue.ParsePath("context"), map[string]any{
		"releaseName": releaseName,
		"base":        base,
	})

	keyVal := program.LookupPath(cue.ParsePath("#targetDeploymentKey"))
	if err := keyVal.Validate(cue.Concrete(true)); err != nil {
		prefix, _ := program.LookupPath(cue.ParsePath("#EffectivePrefix.prefix")).String()
		return nil, fmt.Errorf("Deployment metadata.name %q does not match effective NXS naming prefix %q for release %q (set releasePrefix in --base-values or rename the Deployment): %w",
			input.GetName(), prefix, releaseName, err)
	}
	if err := program.Err(); err != nil {
		return nil, fmt.Errorf("apply CUE context: %w", err)
	}

	output := program.LookupPath(cue.ParsePath("output"))
	if err := output.Err(); err != nil {
		return nil, fmt.Errorf("evaluate CUE output: %w", err)
	}
	if err := output.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("CUE output is not concrete: %w", err)
	}

	var result map[string]any
	if err := output.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode CUE output: %w", err)
	}
	return result, nil
}
