package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/renameio/v2"
	"github.com/riftonix/helmorph/internal/helmorph"
	"github.com/spf13/cobra"
)

func newBasifyCmd() *cobra.Command {
	var rewrite bool
	cmd := &cobra.Command{
		Use:   "basify [flags] <values1.yaml> <values2.yaml> [values3.yaml...]",
		Short: "Extract a shared base Helm values YAML layer from two or more values files using strict-presence majority matching (> 50%) and write it to stdout.",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputs, perms, err := readBasifyInputs(args)
			if err != nil {
				return err
			}
			result, err := helmorph.Basify(inputs)
			if err != nil {
				return fmt.Errorf("basify: %w", err)
			}
			if _, err := cmd.OutOrStdout().Write(result.Base); err != nil {
				return fmt.Errorf("write base values: %w", err)
			}
			if rewrite {
				for i, path := range args {
					if err := renameio.WriteFile(path, result.Overlays[i], perms[i]); err != nil {
						return fmt.Errorf("rewrite %q: %w", path, err)
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&rewrite, "rewrite", false, "Atomically strip extracted common keys from input files in place after writing base values to stdout.")
	return cmd
}

func readBasifyInputs(paths []string) ([][]byte, []os.FileMode, error) {
	seenClean := make(map[string]struct{}, len(paths))
	infos := make([]os.FileInfo, 0, len(paths))
	inputs := make([][]byte, len(paths))
	perms := make([]os.FileMode, len(paths))

	for i, path := range paths {
		cleaned := filepath.Clean(path)
		if _, dup := seenClean[cleaned]; dup {
			return nil, nil, fmt.Errorf("duplicate input file %q", path)
		}
		seenClean[cleaned] = struct{}{}

		info, err := os.Stat(path)
		if err != nil {
			return nil, nil, fmt.Errorf("read values %q: %w", path, err)
		}
		if info.IsDir() {
			return nil, nil, fmt.Errorf("values path %q is a directory", path)
		}
		for _, prev := range infos {
			if os.SameFile(prev, info) {
				return nil, nil, fmt.Errorf("duplicate input file %q", path)
			}
		}
		infos = append(infos, info)

		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("read values %q: %w", path, err)
		}
		inputs[i] = data
		perms[i] = info.Mode().Perm()
	}

	return inputs, perms, nil
}
