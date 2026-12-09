package nxs

import "list"

// Standard NXS map sections where helpers.resources.isEnabled honors `disabled: true`.
#disableableSections: [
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

// NXS resource sections that do not use `disabled: true` and are suppressed per entry with null.
#nullableEntrySections: [
	"extraDeploy",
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

output: {
	// Disable extraneous deployments present in base.
	for section, entries in context.base if section == "deployments" && entries != null {
		for k, v in entries if k != #targetDeploymentKey && v != null && !(#isDisabled & {#entry: v}).result {
			deployments: "\(k)": disabled: true
		}
	}

	// Disable extraneous resources in all other standard NXS map sections.
	// If a section is a YAML string (allowed by schema for jobs/cronJobs/hooks/networkPolicies/serviceAccount),
	// nullify the section when non-empty.
	for section, entries in context.base if list.Contains(#disableableSections, section) && entries != null {
		if (entries & {...}) != _|_ {
			for k, v in entries if v != null && !(#isDisabled & {#entry: v}).result {
				"\(section)": "\(k)": disabled: true
			}
		}
		if (entries & string) != _|_ && entries != "" {
			"\(section)": null
		}
	}

	// Nullify extraneous entries in non-disabled map sections.
	for section, entries in context.base if list.Contains(#nullableEntrySections, section) && entries != null {
		for k, v in entries if v != null {
			"\(section)": "\(k)": null
		}
	}

	// Nullify non-empty shared env/secret-env sections that generate ConfigMaps/Secrets.
	for section, entries in context.base if list.Contains(#nullableTopSections, section) && entries != null {
		if (entries & string) != _|_ && entries != "" {
			"\(section)": null
		}
		if (entries & {...}) != _|_ && len(entries) > 0 {
			"\(section)": null
		}
	}
}
