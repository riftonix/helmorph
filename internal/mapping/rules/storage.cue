package nxs

// #MapPVC maps v1 PersistentVolumeClaim to NXS pvcs.<key>.
#MapPVC: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "PersistentVolumeClaim"
		metadata:   #CommonMetadata
		spec: close({
			accessModes: [...string] & [_, ...]
			volumeMode?:       string
			volumeName?:       string
			storageClassName?: string
			selector?:         {...}
			resources: close({
				requests: close({
					storage: string & !=""
				})
			})
		})
	})

	section: "pvcs"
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
		accessModes: in.spec.accessModes
		size:        in.spec.resources.requests.storage
		for k, v in in.spec {
			if k == "volumeMode" {
				if v != "" {
					volumeMode: v
				}
			}
			if k == "volumeName" {
				if v != "" {
					volumeName: v
				}
			}
			if k == "storageClassName" {
				if v != "" {
					storageClassName: v
				}
			}
			if k == "selector" {
				if len(v) > 0 {
					selector: v
				}
			}
		}
	}
}

// #MapPV maps v1 PersistentVolume to NXS pvs.<key> using NXS pv.yml spec passthrough.
#MapPV: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "PersistentVolume"
		metadata:   #CommonMetadata
		spec:       {...}
	})

	section: "pvs"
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
		spec: in.spec
	}
}
