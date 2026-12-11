# Helmorph Documentation

Helmorph converts Kubernetes manifests and Helm releases (`helm get all`, `helm get manifest`, `kubectl get -o yaml`) into render-verified `values.yaml` for the NXS Universal Chart (`3.2.5`).

- [Tutorials](tutorials/README.md): convert and verify the bundled example or a Helm release pipe.
- [How-to guides](how-to/README.md): convert releases with `--base-values`, `--strict`, and `verify`.
- [Reference](reference/README.md): look up CLI flags, input formats, fallback behavior, and exit codes.
- [Explanation](explanation/README.md): understand shared normalization, render verification, and `extraDeploy` fallback.
