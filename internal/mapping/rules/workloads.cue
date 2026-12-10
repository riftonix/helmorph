package nxs

import "list"

// #CommonMetadata accepts cleaned Kubernetes ObjectMeta fields.
#CommonMetadata: {
	name:         string & !=""
	namespace?:   string | null
	labels?:      {[string]: string} | null
	annotations?: {[string]: string} | null
}

// #PodTemplateMeta accepts cleaned PodTemplateSpec metadata.
#PodTemplateMeta: {
	name?:        string
	labels?:      {[string]: string} | null
	annotations?: {[string]: string} | null
}

// #StrictSelector accepts only matchLabels (NXS 3.2.5 does not support matchExpressions).
#StrictSelector: close({
	matchLabels: [string]: string
})

// #MapDeployment maps apps/v1 Deployment to NXS deployments.<key>.
#MapDeployment: {
	ctx: #Context
	in: close({
		apiVersion: "apps/v1"
		kind:       "Deployment"
		metadata:   #CommonMetadata
		spec: close({
			replicas?:                int
			strategy?:                {...}
			progressDeadlineSeconds?: int
			revisionHistoryLimit?:    int
			selector?:                #StrictSelector
			template: close({
				metadata?: #PodTemplateMeta
				spec:      #PodSpecInput
			})
		})
	})

	section: "deployments"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _selectorObj = (#OptMap & {#obj: in.spec, #k: "selector"}).val
	let _matchLabels = (#OptMap & {#obj: _selectorObj, #k: "matchLabels"}).val
	let _extraSelector = (#ExtraSelectorLabels & {#ctx: ctx, #selector: _matchLabels}).result
	let _tmplMeta = (#OptMap & {#obj: in.spec.template, #k: "metadata"}).val
	let _podLabels = (#ExtraPodLabels & {
		#podLabels:      (#OptMap & {#obj: _tmplMeta, #k: "labels"}).val
		#selectorLabels: _extraSelector
	}).result
	let _podAnnotations = (#OptMap & {#obj: _tmplMeta, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		if len(_extraSelector) > 0 {
			extraSelectorLabels: _extraSelector
		}
		if len(_podLabels) > 0 {
			podLabels: _podLabels
		}
		if len(_podAnnotations) > 0 {
			podAnnotations: _podAnnotations
		}
		for k, v in in.spec {
			if k == "replicas" {
				replicas: v
			}
			if k == "strategy" {
				if len(v) > 0 {
					strategy: v
				}
			}
			if k == "progressDeadlineSeconds" {
				if v != 600 {
					progressDeadlineSeconds: v
				}
			}
			if k == "revisionHistoryLimit" {
				revisionHistoryLimit: v
			}
		}
		(#MapPodSpecFields & {#in: in.spec.template.spec}).out
	}
}

// #MapStatefulSet maps apps/v1 StatefulSet to NXS statefulSets.<key>.
// Note: NXS 3.2.5 statefulset.yml does not render updateStrategy or podManagementPolicy;
// those fields fail closed validation and route to extraDeploy.
#MapStatefulSet: {
	ctx: #Context
	in: close({
		apiVersion: "apps/v1"
		kind:       "StatefulSet"
		metadata:   #CommonMetadata
		spec: close({
			replicas?:             int
			serviceName?:          string
			minReadySeconds?:      int
			revisionHistoryLimit?: int
			selector?:             #StrictSelector
			template: close({
				metadata?: #PodTemplateMeta
				spec:      #PodSpecInput
			})
			volumeClaimTemplates?: [...{...}]
		})
	})

	section: "statefulSets"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _selectorObj = (#OptMap & {#obj: in.spec, #k: "selector"}).val
	let _matchLabels = (#OptMap & {#obj: _selectorObj, #k: "matchLabels"}).val
	let _extraSelector = (#ExtraSelectorLabels & {#ctx: ctx, #selector: _matchLabels}).result
	let _tmplMeta = (#OptMap & {#obj: in.spec.template, #k: "metadata"}).val
	let _podLabels = (#ExtraPodLabels & {
		#podLabels:      (#OptMap & {#obj: _tmplMeta, #k: "labels"}).val
		#selectorLabels: _extraSelector
	}).result
	let _podAnnotations = (#OptMap & {#obj: _tmplMeta, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		if len(_extraSelector) > 0 {
			extraSelectorLabels: _extraSelector
		}
		if len(_podLabels) > 0 {
			podLabels: _podLabels
		}
		if len(_podAnnotations) > 0 {
			podAnnotations: _podAnnotations
		}
		for k, v in in.spec {
			if k == "replicas" {
				replicas: v
			}
			if k == "serviceName" {
				if v != "" {
					let _svcKey = (#ResourceKey & {"ctx": ctx, name: v}).key
					if _svcKey != key {
						serviceName: _svcKey
					}
				}
			}
			if k == "minReadySeconds" {
				minReadySeconds: v
			}
			if k == "revisionHistoryLimit" {
				revisionHistoryLimit: v
			}
			if k == "volumeClaimTemplates" {
				if len(v) > 0 {
					volumeClaimTemplates: v
				}
			}
		}
		(#MapPodSpecFields & {#in: in.spec.template.spec}).out
	}
}

// #MapDaemonSet maps apps/v1 DaemonSet to NXS daemonSets.<key>.
#MapDaemonSet: {
	ctx: #Context
	in: close({
		apiVersion: "apps/v1"
		kind:       "DaemonSet"
		metadata:   #CommonMetadata
		spec: close({
			updateStrategy?:       {...}
			minReadySeconds?:      int
			revisionHistoryLimit?: int
			selector?:             #StrictSelector
			template: close({
				metadata?: #PodTemplateMeta
				spec:      #PodSpecInput
			})
		})
	})

	section: "daemonSets"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _selectorObj = (#OptMap & {#obj: in.spec, #k: "selector"}).val
	let _matchLabels = (#OptMap & {#obj: _selectorObj, #k: "matchLabels"}).val
	let _extraSelector = (#ExtraSelectorLabels & {#ctx: ctx, #selector: _matchLabels}).result
	let _tmplMeta = (#OptMap & {#obj: in.spec.template, #k: "metadata"}).val
	let _podLabels = (#ExtraPodLabels & {
		#podLabels:      (#OptMap & {#obj: _tmplMeta, #k: "labels"}).val
		#selectorLabels: _extraSelector
	}).result
	let _podAnnotations = (#OptMap & {#obj: _tmplMeta, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		if len(_extraSelector) > 0 {
			extraSelectorLabels: _extraSelector
		}
		if len(_podLabels) > 0 {
			podLabels: _podLabels
		}
		if len(_podAnnotations) > 0 {
			podAnnotations: _podAnnotations
		}
		for k, v in in.spec {
			if k == "updateStrategy" {
				if len(v) > 0 {
					strategy: v
				}
			}
			if k == "minReadySeconds" {
				minReadySeconds: v
			}
			if k == "revisionHistoryLimit" {
				revisionHistoryLimit: v
			}
		}
		(#MapPodSpecFields & {#in: in.spec.template.spec}).out
	}
}

// #MapPod maps v1 Pod to NXS pods.<key>.
#MapPod: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "Pod"
		metadata:   #CommonMetadata
		spec:       #PodSpecInput
	})

	section: "pods"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		(#MapPodSpecFields & {#in: in.spec}).out
	}
}

// #JobSpecInput strictly enumerates batch/v1 Job spec fields supported by NXS 3.2.5.
#JobSpecInput: close({
	parallelism?:             int
	completions?:             int
	activeDeadlineSeconds?:   int
	backoffLimit?:            int
	ttlSecondsAfterFinished?: int
	template: close({
		metadata?: #PodTemplateMeta
		spec:      #PodSpecInput
	})
})

#MapJobFields: {
	#spec: #JobSpecInput

	let _tmplMeta = (#OptMap & {#obj: #spec.template, #k: "metadata"}).val
	let _podLabels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: _tmplMeta, #k: "labels"}).val}).result
	let _podAnnotations = (#OptMap & {#obj: _tmplMeta, #k: "annotations"}).val

	out: {
		for k, v in #spec {
			if k == "parallelism" {
				parallelism: v
			}
			if k == "completions" {
				completions: v
			}
			if k == "activeDeadlineSeconds" {
				activeDeadlineSeconds: v
			}
			if k == "backoffLimit" {
				backoffLimit: v
			}
			if k == "ttlSecondsAfterFinished" {
				ttlSecondsAfterFinished: v
			}
		}
		if len(_podLabels) > 0 {
			podLabels: _podLabels
		}
		if len(_podAnnotations) > 0 {
			podAnnotations: _podAnnotations
		}
		(#MapPodSpecFields & {#in: #spec.template.spec}).out
	}
}

// #MapJob maps a non-hook batch/v1 Job to NXS jobs.<key>.
#MapJob: {
	ctx: #Context
	in: close({
		apiVersion: "batch/v1"
		kind:       "Job"
		metadata:   #CommonMetadata
		spec:       #JobSpecInput
	})

	section: "jobs"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		(#MapJobFields & {#spec: in.spec}).out
	}
}

#hookAnnotationKeys: [
	"helm.sh/hook",
	"helm.sh/hook-weight",
	"helm.sh/hook-delete-policy",
]

// #MapHook maps a batch/v1 Job carrying helm.sh/hook annotations to NXS hooks.<key>.
#MapHook: {
	ctx: #Context
	in: close({
		apiVersion: "batch/v1"
		kind:       "Job"
		metadata: {
			name:         string & !=""
			namespace?:   string | null
			labels?:      {[string]: string} | null
			annotations: {
				"helm.sh/hook": string & !=""
				[string]:       string
			}
		}
		spec: #JobSpecInput
	})

	section: "hooks"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _extraAnnotations = {
		for k, v in in.metadata.annotations if !list.Contains(#hookAnnotationKeys, k) {
			"\(k)": v
		}
	}

	entry: {
		if _baseDisabled {
			disabled: false
		}
		kind: in.metadata.annotations["helm.sh/hook"]
		for k, v in in.metadata.annotations {
			if k == "helm.sh/hook-weight" {
				weight: v
			}
			if k == "helm.sh/hook-delete-policy" {
				deletePolicy: v
			}
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_extraAnnotations) > 0 {
			annotations: _extraAnnotations
		}
		(#MapJobFields & {#spec: in.spec}).out
	}
}

// #MapCronJob maps batch/v1 CronJob to NXS cronJobs.<key>.
#MapCronJob: {
	ctx: #Context
	in: close({
		apiVersion: "batch/v1"
		kind:       "CronJob"
		metadata:   #CommonMetadata
		spec: close({
			schedule:                    string & !=""
			timeZone?:                   string
			suspend?:                    bool
			concurrencyPolicy?:          "Allow" | "Forbid"
			startingDeadlineSeconds?:    int
			successfulJobsHistoryLimit?: int
			failedJobsHistoryLimit?:     int
			jobTemplate: close({
				metadata?: {
					labels?:      {[string]: string} | null
					annotations?: {[string]: string} | null
				}
				spec: #JobSpecInput
			})
		})
	})

	section: "cronJobs"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _jtMeta = (#OptMap & {#obj: in.spec.jobTemplate, #k: "metadata"}).val
	let _jobLabels = (#OptMap & {#obj: _jtMeta, #k: "labels"}).val
	let _jobAnnotations = (#OptMap & {#obj: _jtMeta, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		schedule: in.spec.schedule
		for k, v in in.spec {
			if k == "timeZone" {
				if v != "" {
					timeZone: v
				}
			}
			if k == "suspend" {
				suspend: v
			}
			if k == "concurrencyPolicy" {
				if v == "Forbid" {
					singleOnly: true
				}
			}
			if k == "startingDeadlineSeconds" {
				startingDeadlineSeconds: v
			}
			if k == "successfulJobsHistoryLimit" {
				successfulJobsHistoryLimit: v
			}
			if k == "failedJobsHistoryLimit" {
				failedJobsHistoryLimit: v
			}
		}
		if len(_jobLabels) > 0 {
			jobLabels: _jobLabels
		}
		if len(_jobAnnotations) > 0 {
			jobAnnotations: _jobAnnotations
		}
		(#MapJobFields & {#spec: in.spec.jobTemplate.spec}).out
	}
}
