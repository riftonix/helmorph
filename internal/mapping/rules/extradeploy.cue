package nxs

// #FormatExtraDeploy wraps prepared fallback Kubernetes manifests under
// output.extraDeploy keyed by their deterministic NXS entry keys.
#FormatExtraDeploy: {
	entries: [string]: {...}
	output: {
		if len(entries) > 0 {
			extraDeploy: {
				for k, v in entries {
					"\(k)": v
				}
			}
		}
	}
}
