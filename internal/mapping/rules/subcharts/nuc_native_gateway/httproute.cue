package nuc_native_gateway

import "helmorph.local/nxs"

// #MapHTTPRoute maps gateway.networking.k8s.io/v1 (or v1beta1) HTTPRoute
// to nuc-native-gateway.httpRoutes.<metadata.name>.
// spec is passed through verbatim (freeFormObject in nuc-native-gateway 1.0.7),
// while Go template delimiters inside spec are escaped on the Go side because
// nuc-native-gateway renders spec via Helm tpl.
#MapHTTPRoute: {
	ctx: nxs.#Context
	in: close({
		apiVersion: "gateway.networking.k8s.io/v1" | "gateway.networking.k8s.io/v1beta1"
		kind:       "HTTPRoute"
		metadata:   nxs.#CommonMetadata & {
			name: !="__helm_docs_example__"
		}
		spec?: {...}
	})

	subchart: "nuc-native-gateway"
	section:  "httpRoutes"
	key:      in.metadata.name

	let _gw = (nxs.#OptMap & {#obj: ctx.base, #k: "nuc-native-gateway"}).val
	let _apiVersions = (nxs.#OptMap & {#obj: _gw, #k: "apiVersions"}).val
	let _defaultAPIVersion = [
		for k, v in _apiVersions if k == "httpRoute" && v != null && v != "" {v},
		"gateway.networking.k8s.io/v1",
	][0]

	let _commonLabels = (nxs.#OptMap & {#obj: _gw, #k: "commonLabels"}).val
	let _commonAnnotations = (nxs.#OptMap & {#obj: _gw, #k: "commonAnnotations"}).val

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
