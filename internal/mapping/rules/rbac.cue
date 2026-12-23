package nxs

// #MapServiceAccount maps v1 ServiceAccount to NXS serviceAccount.<key>.
// nxs-universal-chart serviceaccount.yml does not render automountServiceAccountToken or
// secrets; those fields fail closed validation and route to extraDeploy.
#MapServiceAccount: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "ServiceAccount"
		metadata:   #CommonMetadata
		imagePullSecrets?: [...close({
			name: string & !=""
		})]
	})

	section: "serviceAccount"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val

	let _fields = {
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		for k, v in in if k == "imagePullSecrets" {
			if len(v) > 0 {
				imagePullSecrets: v
			}
		}
	}

	entry: _fields & {
		// The chart skips empty resource entries.
		if _baseDisabled || len(_fields) == 0 {
			disabled: false
		}
	}
}
