package nxs

// #MapHPA maps autoscaling/v2 or autoscaling/v2beta2 HorizontalPodAutoscaler
// to NXS hpas.<key>.
#MapHPA: {
	ctx: #Context
	in: close({
		apiVersion: "autoscaling/v2" | "autoscaling/v2beta2"
		kind:       "HorizontalPodAutoscaler"
		metadata:   #CommonMetadata
		spec: close({
			scaleTargetRef: close({
				apiVersion?: string
				kind?:       string
				name:        string & !=""
			})
			minReplicas?: int
			maxReplicas:  int
			metrics: [...{...}] & [_, ...]
			behavior?: {...}
		})
	})

	section: "hpas"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val

	entry: {
		if _baseDisabled {
			disabled: false
		}
		if in.apiVersion != "autoscaling/v2" {
			apiVersion: in.apiVersion
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		scaleTargetRef: {
			for k, v in in.spec.scaleTargetRef {
				if k == "apiVersion" && v != "" {
					apiVersion: v
				}
				if k == "kind" && v != "" {
					kind: v
				}
			}
			name: (#ResourceKey & {"ctx": ctx, name: in.spec.scaleTargetRef.name}).key
		}
		for k, v in in.spec {
			if k == "minReplicas" {
				minReplicas: v
			}
			if k == "behavior" {
				if len(v) > 0 {
					behavior: v
				}
			}
		}
		maxReplicas: in.spec.maxReplicas
		metrics:     in.spec.metrics
	}
}

// #MapPDB maps policy/v1 PodDisruptionBudget to NXS pdbs.<key>.
#MapPDB: {
	ctx: #Context
	in: close({
		apiVersion: "policy/v1"
		kind:       "PodDisruptionBudget"
		metadata:   #CommonMetadata
		spec: close({
			minAvailable?:               int | string
			maxUnavailable?:             int | string
			unhealthyPodEvictionPolicy?: string
			selector?:                   #StrictSelector
		})
	})

	section: "pdbs"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _selectorObj = (#OptMap & {#obj: in.spec, #k: "selector"}).val
	let _matchLabels = (#OptMap & {#obj: _selectorObj, #k: "matchLabels"}).val
	let _extraSelector = (#ExtraSelectorLabels & {#ctx: ctx, #selector: _matchLabels}).result

	let _fields = {
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		for k, v in in.spec {
			if k == "minAvailable" {
				minAvailable: v
			}
			if k == "maxUnavailable" {
				maxUnavailable: v
			}
			if k == "unhealthyPodEvictionPolicy" {
				if v != "" {
					unhealthyPodEvictionPolicy: v
				}
			}
		}
		if len(_extraSelector) > 0 {
			extraSelectorLabels: _extraSelector
		}
	}

	entry: _fields & {
		// The chart skips empty resource entries.
		if _baseDisabled || len(_fields) == 0 {
			disabled: false
		}
	}
}
