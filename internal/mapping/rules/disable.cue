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

// Resource collections inside the nuc-native-gateway subchart (suppressed via null).
#nucNativeGatewayCollections: [
	"backendTLSPolicies",
	"gatewayClasses",
	"gateways",
	"grpcRoutes",
	"httpRoutes",
	"listenerSets",
	"referenceGrants",
	"tlsRoutes",
]

// Resource collections inside the nuc-victoria-metrics subchart (suppressed via null).
#nucVictoriaMetricsCollections: [
	"vmAlerts",
	"vmProbes",
	"vmRules",
	"vmScrapeConfigs",
	"vmServiceScrapes",
	"vmStaticScrapes",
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
	// mappedSubchartKeys maps subchart -> collection -> resourceKey -> true for subchart resources.
	mappedSubchartKeys: [string]: [string]: [string]: bool
	// preservedTopSections suppresses top-level nullification for sections adopted from base.
	preservedTopSections: [string]: bool

	output: {
		for section, entries in base if list.Contains(#disableableSections, section) && entries != null {
			let _mappedSection = [for mk, mv in mappedKeys if mk == section {mv}, {}][0]
			if (entries & {...}) != _|_ {
				// Filter deleted entries before applying the struct-only check.
				for k, v in entries if v != null if !(#isDisabled & {#entry: v}).result {
					let _isMapped = [for mk, mv in _mappedSection if mk == k && mv == true {true}, false][0]
					if !_isMapped {
						"\(section)": "\(k)": disabled: true
					}
				}
			}
			if (entries & string) != _|_ && entries != "" {
				let _isPreservedTop = [for mk, mv in preservedTopSections if mk == section && mv == true {true}, false][0]
				if !_isPreservedTop {
					"\(section)": null
				}
			}
		}

		for section, entries in base if list.Contains(#nullableEntrySections, section) && entries != null {
			let _mappedSection = [for mk, mv in mappedKeys if mk == section {mv}, {}][0]
			for k, v in entries if v != null {
				let _isMapped = [for mk, mv in _mappedSection if mk == k && mv == true {true}, false][0]
				if !_isMapped {
					"\(section)": "\(k)": null
				}
			}
		}

		for section, entries in base if section == "extraDeploy" && entries != null {
			let _mappedExtra = [for mk, mv in mappedKeys if mk == "extraDeploy" {mv}, {}][0]
			for k, v in entries if v != null {
				let _isMapped = [for mk, mv in _mappedExtra if mk == k && mv == true {true}, false][0]
				if !_isMapped {
					extraDeploy: "\(k)": null
				}
			}
		}

		for section, entries in base if list.Contains(#nullableTopSections, section) && entries != null {
			let _isPreservedTop = [for mk, mv in preservedTopSections if mk == section && mv == true {true}, false][0]
			if !_isPreservedTop {
				if (entries & string) != _|_ && entries != "" {
					"\(section)": null
				}
				if (entries & {...}) != _|_ && len(entries) > 0 {
					"\(section)": null
				}
			}
		}

		for subchart, cfg in base if subchart == "nuc-native-gateway" && cfg != null && (cfg & {...}) != _|_ {
			let _enabled = [for k, v in cfg if k == "enabled" && v == true {true}, false][0]
			let _mappedSub = [for mk, mv in mappedSubchartKeys if mk == subchart {mv}, {}][0]
			let _hasMapped = [
				for _, secMap in _mappedSub for _, isMapped in secMap if isMapped == true {true},
				false,
			][0]
			if _enabled && !_hasMapped {
				"\(subchart)": enabled: false
			}
			if _hasMapped {
				for col, entries in cfg if list.Contains(#nucNativeGatewayCollections, col) && entries != null && (entries & {...}) != _|_ {
					let _mappedCol = [for mk, mv in _mappedSub if mk == col {mv}, {}][0]
					for k, v in entries if v != null && k != "__helm_docs_example__" {
						let _isMapped = [for mk, mv in _mappedCol if mk == k && mv == true {true}, false][0]
						if !_isMapped {
							"\(subchart)": "\(col)": "\(k)": null
						}
					}
				}
			}
		}

		for subchart, cfg in base if subchart == "nuc-victoria-metrics" && cfg != null && (cfg & {...}) != _|_ {
			let _enabled = [for k, v in cfg if k == "enabled" && v == true {true}, false][0]
			let _mappedSub = [for mk, mv in mappedSubchartKeys if mk == subchart {mv}, {}][0]
			let _hasMapped = [
				for _, secMap in _mappedSub for _, isMapped in secMap if isMapped == true {true},
				false,
			][0]
			if _enabled && !_hasMapped {
				"\(subchart)": enabled: false
			}
			if _hasMapped {
				for col, entries in cfg if list.Contains(#nucVictoriaMetricsCollections, col) && entries != null && (entries & {...}) != _|_ {
					let _mappedCol = [for mk, mv in _mappedSub if mk == col {mv}, {}][0]
					for k, v in entries if v != null {
						let _isMapped = [for mk, mv in _mappedCol if mk == k && mv == true {true}, false][0]
						if !_isMapped {
							"\(subchart)": "\(col)": "\(k)": null
						}
					}
				}
			}
		}
	}
}
