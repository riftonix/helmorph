package nuc_victoria_metrics

import "helmorph.local/nxs"

// #MapVMServiceScrape maps operator.victoriametrics.com/v1beta1 VMServiceScrape
// to nuc-victoria-metrics.vmServiceScrapes.<key>.
// spec is passed through verbatim (freeFormObject in nuc-victoria-metrics 1.0.5,
// rendered via plain toYaml without Helm tpl).
#MapVMServiceScrape: {
	ctx: nxs.#Context
	in: close({
		apiVersion: "operator.victoriametrics.com/v1beta1"
		kind:       "VMServiceScrape"
		metadata:   nxs.#CommonMetadata
		spec?: {...}
	})

	subchart: "nuc-victoria-metrics"
	section:  "vmServiceScrapes"
	key:      in.metadata.name

	let _vm = (nxs.#OptMap & {#obj: ctx.base, #k: "nuc-victoria-metrics"}).val
	let _apiVersions = (nxs.#OptMap & {#obj: _vm, #k: "apiVersions"}).val
	let _defaultAPIVersion = [
		for k, v in _apiVersions if k == "vmServiceScrape" && v != null && v != "" {v},
		"operator.victoriametrics.com/v1beta1",
	][0]

	let _commonLabels = (nxs.#OptMap & {#obj: _vm, #k: "commonLabels"}).val
	let _commonAnnotations = (nxs.#OptMap & {#obj: _vm, #k: "commonAnnotations"}).val

	let _rawLabels = (nxs.#StripManagedLabels & {
		#labels: (nxs.#OptMap & {#obj: in.metadata, #k: "labels"}).val
	}).result
	let _labels = {
		for k, v in _rawLabels if !([for ck, cv in _commonLabels if ck == k && cv == v {true}, false][0]) {
			"\(k)": v
		}
	}

	let _rawAnnotations = (nxs.#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _annotations = {
		for k, v in _rawAnnotations if !([for ck, cv in _commonAnnotations if ck == k && cv == v {true}, false][0]) {
			"\(k)": v
		}
	}

	let _namespace = [
		for k, v in in.metadata if k == "namespace" && v != null && v != "" {v},
		"",
	][0]

	entry: {
		name: in.metadata.name
		if in.apiVersion != _defaultAPIVersion {
			apiVersion: in.apiVersion
		}
		if _namespace != "" {
			namespace: _namespace
		}
		if len(_labels) > 0 {
			labels: _labels
		}
		if len(_annotations) > 0 {
			annotations: _annotations
		}
		for k, v in in if k == "spec" && v != null {
			spec: v
		}
	}
}
