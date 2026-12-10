package nxs

import "list"

// Standard NXS map sections where helpers.resources.isEnabled honors `disabled: true`.
#disableableSections: [
	"deployments",
	"daemonSets",
	"statefulSets",
	"pods",
	"jobs",
	"cronJobs",
	"hooks",
	"services",
	"ingresses",
	"networkPolicies",
	"configMaps",
	"secrets",
	"sealedSecrets",
	"hpas",
	"pdbs",
	"serviceAccount",
	"pvs",
	"pvcs",
]

// NXS resource sections suppressed per entry with null.
#nullableEntrySections: [
	"imagePullSecrets",
]

// NXS top-level shared env/secret-env sections that generate ConfigMaps/Secrets when non-empty.
#nullableTopSections: [
	"envs",
	"envsString",
	"secretEnvs",
	"secretEnvsString",
]

#isDisabled: {
	#entry: {...}
	result: [
		for k, v in #entry if k == "disabled" && v == true {true},
		false,
	][0]
}

// #DisableBase computes overlay disablement entries for resources defined in #base
// that are not present in #mappedKeys.
#DisableBase: {
	base: {...}
	// mappedKeys maps section -> resourceKey -> true for resources being emitted natively.
	mappedKeys: [string]: [string]: bool
	// When filterExtraDeploy is true, only keys listed in activeExtraDeploy are nullified.
	// When false, all non-null base extraDeploy entries are nullified.
	filterExtraDeploy:  bool | *false
	activeExtraDeploy: [string]: bool

	output: {
		for section, entries in base if list.Contains(#disableableSections, section) && entries != null {
			let _mappedSection = [for mk, mv in mappedKeys if mk == section {mv}, {}][0]
			if (entries & {...}) != _|_ {
				for k, v in entries if v != null && !(#isDisabled & {#entry: v}).result {
					let _isMapped = [for mk, mv in _mappedSection if mk == k && mv == true {true}, false][0]
					if !_isMapped {
						"\(section)": "\(k)": disabled: true
					}
				}
			}
			if (entries & string) != _|_ && entries != "" {
				"\(section)": null
			}
		}

		for section, entries in base if list.Contains(#nullableEntrySections, section) && entries != null {
			for k, v in entries if v != null {
				"\(section)": "\(k)": null
			}
		}

		for section, entries in base if section == "extraDeploy" && entries != null {
			let _mappedExtra = [for mk, mv in mappedKeys if mk == "extraDeploy" {mv}, {}][0]
			for k, v in entries if v != null {
				let _isMapped = [for mk, mv in _mappedExtra if mk == k && mv == true {true}, false][0]
				let _isActive = [
					if !filterExtraDeploy {true},
					for ak, av in activeExtraDeploy if ak == k && av == true {true},
					false,
				][0]
				if !_isMapped && _isActive {
					extraDeploy: "\(k)": null
				}
			}
		}

		for section, entries in base if list.Contains(#nullableTopSections, section) && entries != null {
			if (entries & string) != _|_ && entries != "" {
				"\(section)": null
			}
			if (entries & {...}) != _|_ && len(entries) > 0 {
				"\(section)": null
			}
		}
	}
}
