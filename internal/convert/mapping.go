package convert

import (
	_ "embed"
	"fmt"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

//go:embed rules/deployment.cue
var deploymentRule string

func nativeValues(input *unstructured.Unstructured) (map[string]any, error) {
	context := cuecontext.New()
	program := context.CompileString(deploymentRule)
	if err := program.Err(); err != nil {
		return nil, fmt.Errorf("compile embedded CUE rule: %w", err)
	}
	program = program.FillPath(cue.ParsePath("input"), input.Object)
	if err := program.Err(); err != nil {
		return nil, fmt.Errorf("apply CUE input: %w", err)
	}
	output := program.LookupPath(cue.ParsePath("output"))
	if err := output.Err(); err != nil {
		return nil, fmt.Errorf("evaluate CUE output: %w", err)
	}
	if err := output.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("CUE output is not concrete: %w", err)
	}

	var local map[string]any
	if err := output.Decode(&local); err != nil {
		return nil, fmt.Errorf("decode CUE output: %w", err)
	}
	return map[string]any{
		"releasePrefix": "-",
		"deployments": map[string]any{
			input.GetName(): local,
		},
	}, nil
}
