package nxs

import "list"

// #AdoptRef identifies one base entry that can adopt a target resource.
#AdoptRef: {
	section:    string | *""
	subchart:   string | *""
	collection: string | *""
	key:        string | *""
	topSection: string | *""
}

// Maps Kubernetes resource Kind to candidate NXS disableable sections.
#kindDisableableSections: {
	Deployment:              ["deployments"]
	DaemonSet:               ["daemonSets"]
	StatefulSet:             ["statefulSets"]
	Pod:                     ["pods"]
	Job:                     ["jobs", "hooks"]
	CronJob:                 ["cronJobs"]
	Service:                 ["services"]
	Ingress:                 ["ingresses"]
	NetworkPolicy:           ["networkPolicies"]
	ConfigMap:               ["configMaps"]
	Secret:                  ["secrets"]
	SealedSecret:            ["sealedSecrets"]
	HorizontalPodAutoscaler: ["hpas"]
	PodDisruptionBudget:     ["pdbs"]
	ServiceAccount:          ["serviceAccount"]
	PersistentVolume:        ["pvs"]
	PersistentVolumeClaim:   ["pvcs"]
}

// Maps Kubernetes resource Kind to candidate NXS nullable entry sections.
#kindNullableEntrySections: {
	Secret: ["imagePullSecrets"]
}

// Maps Kubernetes resource Kind to candidate NXS nullable top-level sections.
#kindNullableTopSections: {
	ConfigMap: ["envs", "envsString"]
	Secret:    ["secretEnvs", "secretEnvsString"]
}

// Maps Kubernetes resource Kind to candidate subchart collections.
#kindSubchartCollection: {
	BackendTLSPolicy: {subchart: "nuc-native-gateway", collection: "backendTLSPolicies"}
	GatewayClass:     {subchart: "nuc-native-gateway", collection: "gatewayClasses"}
	Gateway:          {subchart: "nuc-native-gateway", collection: "gateways"}
	GRPCRoute:        {subchart: "nuc-native-gateway", collection: "grpcRoutes"}
	HTTPRoute:        {subchart: "nuc-native-gateway", collection: "httpRoutes"}
	ListenerSet:      {subchart: "nuc-native-gateway", collection: "listenerSets"}
	ReferenceGrant:   {subchart: "nuc-native-gateway", collection: "referenceGrants"}
	TLSRoute:         {subchart: "nuc-native-gateway", collection: "tlsRoutes"}
	VMAlert:          {subchart: "nuc-victoria-metrics", collection: "vmAlerts"}
	VMProbe:          {subchart: "nuc-victoria-metrics", collection: "vmProbes"}
	VMRule:           {subchart: "nuc-victoria-metrics", collection: "vmRules"}
	VMScrapeConfig:   {subchart: "nuc-victoria-metrics", collection: "vmScrapeConfigs"}
	VMServiceScrape:  {subchart: "nuc-victoria-metrics", collection: "vmServiceScrapes"}
	VMStaticScrape:   {subchart: "nuc-victoria-metrics", collection: "vmStaticScrapes"}
}

// #AdoptCandidates lists active, not-yet-adopted base entries that may render
// a resource of kind.
#AdoptCandidates: {
	base: {...}
	kind: string
	adoptedKeys: [string]: [string]: bool
	adoptedSubchartKeys: [string]: [string]: [string]: bool
	adoptedTopSections: [string]: bool

	let _disableableSecs = [for k, v in #kindDisableableSections if k == kind {v}, []][0]
	let _nullableEntrySecs = [for k, v in #kindNullableEntrySections if k == kind {v}, []][0]
	let _nullableTopSecs = [for k, v in #kindNullableTopSections if k == kind {v}, []][0]
	let _subTargets = [for k, v in #kindSubchartCollection if k == kind {v}]

	let _disableableEntries = [
		for sec, entries in base if list.Contains(_disableableSecs, sec) && entries != null
		if (entries & {...}) != _|_
		let _adoptedSec = [for mk, mv in adoptedKeys if mk == sec {mv}, {}][0]
		for k, v in entries if v != null && !(#isDisabled & {#entry: v}).result
		let _isAdopted = [for mk, mv in _adoptedSec if mk == k && mv == true {true}, false][0]
		if !_isAdopted {
			#AdoptRef & {
				section: sec
				key:     k
			}
		},
	]

	let _disableableStrings = [
		for sec, entries in base if list.Contains(_disableableSecs, sec) && entries != null
		if (entries & string) != _|_ && entries != ""
		let _isAdopted = [for mk, mv in adoptedTopSections if mk == sec && mv == true {true}, false][0]
		if !_isAdopted {
			#AdoptRef & {
				topSection: sec
			}
		},
	]

	let _nullableEntries = [
		for sec, entries in base if list.Contains(_nullableEntrySecs, sec) && entries != null
		if (entries & {...}) != _|_
		let _adoptedSec = [for mk, mv in adoptedKeys if mk == sec {mv}, {}][0]
		for k, v in entries if v != null
		let _isAdopted = [for mk, mv in _adoptedSec if mk == k && mv == true {true}, false][0]
		if !_isAdopted {
			#AdoptRef & {
				section: sec
				key:     k
			}
		},
	]

	let _nullableTops = [
		for sec, entries in base if list.Contains(_nullableTopSecs, sec) && entries != null
		let _isNonEmpty = ((entries & string) != _|_ && entries != "") || ((entries & {...}) != _|_ && len(entries) > 0)
		let _isAdopted = [for mk, mv in adoptedTopSections if mk == sec && mv == true {true}, false][0]
		if _isNonEmpty && !_isAdopted {
			#AdoptRef & {
				topSection: sec
			}
		},
	]

	let _extraDeployEntries = [
		for sec, entries in base if sec == "extraDeploy" && entries != null
		if (entries & {...}) != _|_
		let _adoptedExtra = [for mk, mv in adoptedKeys if mk == "extraDeploy" {mv}, {}][0]
		for k, v in entries if v != null
		let _isAdopted = [for mk, mv in _adoptedExtra if mk == k && mv == true {true}, false][0]
		if !_isAdopted {
			#AdoptRef & {
				section: "extraDeploy"
				key:     k
			}
		},
	]

	let _subchartEntries = [
		for target in _subTargets
		for sub, cfg in base if sub == target.subchart && cfg != null && (cfg & {...}) != _|_
		let _enabled = [for k, v in cfg if k == "enabled" && v == true {true}, false][0]
		if _enabled
		let _adoptedSub = [for mk, mv in adoptedSubchartKeys if mk == sub {mv}, {}][0]
		for col, entries in cfg if col == target.collection && entries != null && (entries & {...}) != _|_
		let _adoptedCol = [for mk, mv in _adoptedSub if mk == col {mv}, {}][0]
		for k, v in entries if v != null && !(sub == "nuc-native-gateway" && k == "__helm_docs_example__")
		let _isAdopted = [for mk, mv in _adoptedCol if mk == k && mv == true {true}, false][0]
		if !_isAdopted {
			#AdoptRef & {
				subchart:   sub
				collection: col
				key:        k
			}
		},
	]

	candidates: list.Concat([
		_disableableEntries,
		_disableableStrings,
		_nullableEntries,
		_nullableTops,
		_extraDeployEntries,
		_subchartEntries,
	])
}
