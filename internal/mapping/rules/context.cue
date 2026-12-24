package nxs

import (
	"list"
	"strings"
)

// #Context holds rendering and naming context passed from Go into every CUE rule.
#Context: {
	releaseName:              string & !=""
	base:                     {...}
	useUnprefixedFallback:    bool | *false
	useDefaultSelectorLabels: bool | *true
}

// #CommonMetadata accepts cleaned Kubernetes ObjectMeta fields.
#CommonMetadata: {
	name:         string & !=""
	namespace?:   string | null
	labels?:      {[string]: string} | null
	annotations?: {[string]: string} | null
}

// #NXSManagedLabels are unconditionally rendered by nxs-universal-chart
// helpers.app.labels and helpers.app.podSelectorLabels.
#NXSManagedLabels: [
	"app.kubernetes.io/name",
	"app.kubernetes.io/instance",
	"helm.sh/chart",
	"app.kubernetes.io/managed-by",
	"app.kubernetes.io/version",
]

// #DefaultSelectorLabels are rendered by helpers.app.defaultSelectorLabels.
#DefaultSelectorLabels: [
	"app.kubernetes.io/name",
	"app.kubernetes.io/instance",
]

// #EffectivePrefix computes the prefix prepended by nxs-universal-chart
// helpers.app.name and helpers.app.fullname for named resources.
#EffectivePrefix: {
	ctx: #Context

	let _generic = [
		for k, v in ctx.base if k == "generic" && v != null {v},
		{},
	][0]

	let _fullnameOverride = [
		for k, v in _generic if k == "fullnameOverride" && v != null && v != "" {v},
		"",
	][0]

	let _nameOverride = [
		for k, v in ctx.base if k == "nameOverride" && v != null && v != "" {v},
		"",
	][0]

	let _baseName = [
		if _fullnameOverride != "" {_fullnameOverride},
		if _nameOverride != "" {_nameOverride},
		ctx.releaseName,
	][0]

	let _nameSuffix = [
		for k, v in _generic if k == "nameSuffix" && v != null && v != "" {v},
		"",
	][0]

	let _appName = [
		if _nameSuffix != "" {"\(_baseName)-\(_nameSuffix)"},
		_baseName,
	][0]

	let _releasePrefix = [
		for k, v in ctx.base if k == "releasePrefix" && v != null {v},
		"",
	][0]

	appName: _appName

	prefix: [
		if ctx.useUnprefixedFallback {""},
		if _releasePrefix == "-" {""},
		if _releasePrefix != "" {"\(_releasePrefix)-"},
		"\(_appName)-",
	][0]
}

// #ResourceKey derives the NXS map key from metadata.name by reversing
// helpers.app.fullname in nxs-universal-chart.
#ResourceKey: {
	ctx:  #Context
	name: string & !=""

	let _prefix = (#EffectivePrefix & {"ctx": ctx}).prefix

	key: string & !=""
	if _prefix == "" {
		key: name
	}
	if _prefix != "" && strings.HasPrefix(name, _prefix) {
		key: strings.TrimPrefix(name, _prefix)
	}
}

// #StripManagedLabels removes NXS-forced labels from resource or pod metadata labels.
#StripManagedLabels: {
	#labels: [string]: string
	result: {
		for k, v in #labels if !list.Contains(#NXSManagedLabels, k) {
			"\(k)": v
		}
	}
}

// #ExtraSelectorLabels extracts selector labels beyond NXS default selector labels
// when useDefaultSelectorLabels is true, or preserves all selector labels when false.
#ExtraSelectorLabels: {
	#ctx:      #Context
	#selector: [string]: string
	result: {
		if #ctx.useDefaultSelectorLabels {
			for k, v in #selector if !list.Contains(#DefaultSelectorLabels, k) {
				"\(k)": v
			}
		}
		if !#ctx.useDefaultSelectorLabels {
			for k, v in #selector {
				"\(k)": v
			}
		}
	}
}

// #ExtraPodLabels removes NXS managed labels and selector labels already emitted
// by helpers.app.podSelectorLabels.
#ExtraPodLabels: {
	#podLabels:      [string]: string
	#selectorLabels: [string]: string
	result: {
		for k, v in #podLabels if !list.Contains(#NXSManagedLabels, k) {
			let _inSelector = [for sk, _ in #selectorLabels if sk == k {true}, false][0]
			if !_inSelector {
				"\(k)": v
			}
		}
	}
}

// #OptMap returns #obj[#k] when present and non-null, otherwise {}.
#OptMap: {
	#obj: {...}
	#k:   string
	val: [for k, v in #obj if k == #k && v != null {v}, {}][0]
}

// #BaseEntryDisabled reports whether context.base[section][key].disabled == true.
#BaseEntryDisabled: {
	#base:    {...}
	#section: string
	#key:     string

	let _sec = [for k, v in #base if k == #section && v != null {v}, {}][0]
	result: [
		for k, v in _sec if k == #key && v != null {
			[for dk, dv in v if dk == "disabled" && dv == true {true}, false][0]
		},
		false,
	][0]
}

// #workloadGeneralSection maps NXS workload sections to their <section>General keys.
#workloadGeneralSection: {
	deployments:  "deploymentsGeneral"
	statefulSets: "statefulSetsGeneral"
	daemonSets:   "daemonSetsGeneral"
	pods:         "podsGeneral"
	jobs:         "jobsGeneral"
	cronJobs:     "cronJobsGeneral"
	hooks:        "hooksGeneral"
}

// #AdditiveListRule describes how nxs-universal-chart concatenates inherited
// list fields (<section>General / generic) with local workload/container values.
#AdditiveListRule: {
	manifestField:         string
	overlayField:          string
	target:                "pod" | "container"
	includeInitContainers: bool | *false
	inheritedPosition:     "prepend" | "append"
	baseLocalFields:       [...string] | *[overlayField]
	generalFields:         [...string] | *[]
	genericFields:         [...string] | *[]
}

// #workloadAdditiveLists declares additive NXS workload and container lists
// matching nxs-universal-chart nuc-common template concatenation order.
#workloadAdditiveLists: [string]: #AdditiveListRule
#workloadAdditiveLists: {
	volumes: {
		manifestField:     "volumes"
		overlayField:      "extraVolumes"
		target:            "pod"
		inheritedPosition: "append"
		baseLocalFields:   ["extraVolumes", "volumes"]
		generalFields:     ["extraVolumes", "volumes"]
		genericFields:     ["extraVolumes", "volumes"]
	}
	imagePullSecrets: {
		manifestField:     "imagePullSecrets"
		overlayField:      "extraImagePullSecrets"
		target:            "pod"
		inheritedPosition: "append"
		baseLocalFields:   ["extraImagePullSecrets", "imagePullSecrets"]
		genericFields:     ["extraImagePullSecrets"]
	}
	env: {
		manifestField:     "env"
		overlayField:      "env"
		target:            "container"
		inheritedPosition: "prepend"
		generalFields:     ["env"]
	}
	envFrom: {
		manifestField:     "envFrom"
		overlayField:      "envFrom"
		target:            "container"
		inheritedPosition: "prepend"
		generalFields:     ["envFrom"]
	}
	volumeMounts: {
		manifestField:         "volumeMounts"
		overlayField:          "volumeMounts"
		target:                "container"
		includeInitContainers: true
		inheritedPosition:     "append"
		baseLocalFields:       ["volumeMounts", "extraVolumeMounts"]
		generalFields:         ["volumeMounts", "extraVolumeMounts"]
		genericFields:         ["volumeMounts", "extraVolumeMounts"]
	}
}
