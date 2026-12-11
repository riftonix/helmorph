package nxs

import "strings"

// #MapConfigMap maps v1 ConfigMap to NXS configMaps.<key>.
// Rejects reserved key "envs", simultaneous data+binaryData, and values containing
// template delimiters or "b64:" prefixes that NXS helpers.configmaps.renderConfigMap
// would interpret specially.
#MapConfigMap: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "ConfigMap"
		metadata:   #CommonMetadata
		data?: [string]:       string & !~"^b64:" & !~"\\{\\{|\\}\\}"
		binaryData?: [string]: string
	})

	section: "configMaps"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key & !="envs"

	let _data = (#OptMap & {#obj: in, #k: "data"}).val
	let _binaryData = (#OptMap & {#obj: in, #k: "binaryData"}).val

	// NXS configmap.yml fails if both data and binaryData are set.
	_singleDataKind: bool & true
	if len(_data) > 0 && len(_binaryData) > 0 {
		_singleDataKind: false
	}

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
		if len(_data) > 0 {
			data: _data
		}
		if len(_binaryData) > 0 {
			binaryData: _binaryData
		}
	}

	entry: _fields & {
		// The chart skips empty resource entries.
		if _baseDisabled || len(_fields) == 0 {
			disabled: false
		}
	}
}

// #MapSecret maps v1 Secret to NXS secrets.<key>.
// Uses NXS helpers.secrets.encode "b64:" passthrough for data entries so both
// UTF-8 and binary base64 payloads round-trip without double-encoding.
#MapSecret: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "Secret"
		type?:      string
		metadata:   #CommonMetadata
		data?: [string]:       string & =~"^[A-Za-z0-9+/=\\r\\n]*$"
		stringData?: [string]: string & !~"^b64:" & !~"\\{\\{|\\}\\}"
	})

	section: "secrets"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key & !="secret-envs"

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _data = (#OptMap & {#obj: in, #k: "data"}).val
	let _stringData = (#OptMap & {#obj: in, #k: "stringData"}).val
	let _hasData = len(_data) > 0 || len(_stringData) > 0

	let _fields = {
		for k, v in in if k == "type" && v != "" && v != "Opaque" {
			type: v
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		if _hasData {
			data: {
				for k, v in _data {
					"\(k)": "b64:\(strings.TrimSpace(v))"
				}
				for k, v in _stringData {
					"\(k)": v
				}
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
