package optimizer

import "fmt"

// State carries the verified overlay values across optimization passes.
type State struct {
	Overlay map[string]any
}

// Context supplies the read-only merged base layer and Helm-agnostic
// operations required by verified optimization passes.
type Context struct {
	Base   map[string]any
	Copy   func(map[string]any) map[string]any
	Merge  func(...map[string]any) map[string]any
	Render func(map[string]any) ([]byte, error)
	Verify func(map[string]any) bool
}

// Pass is a named semantics-preserving transformation over a verified overlay.
type Pass interface {
	Name() string
	Apply(ctx Context, state State) (State, error)
}

// Run executes passes sequentially, threading State from each pass to the next.
func Run(ctx Context, initial State, passes ...Pass) (State, error) {
	state := initial
	for _, pass := range passes {
		if pass == nil {
			continue
		}
		next, err := pass.Apply(ctx, state)
		if err != nil {
			return State{}, fmt.Errorf("optimizer pass %s: %w", pass.Name(), err)
		}
		state = next
	}
	return state, nil
}
