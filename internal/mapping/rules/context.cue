package nxs

import "strings"

context: {
	releaseName: string & !=""
	base: {...}
}

// #EffectivePrefix computes the prefix prepended by nxs-universal-chart 3.2.5
// helpers.app.name and helpers.app.fullname for named resources.
#EffectivePrefix: {
	let _generic = [
		for k, v in context.base if k == "generic" && v != null {v},
		{},
	][0]

	let _fullnameOverride = [
		for k, v in _generic if k == "fullnameOverride" && v != null && v != "" {v},
		"",
	][0]

	let _nameOverride = [
		for k, v in context.base if k == "nameOverride" && v != null && v != "" {v},
		"",
	][0]

	let _baseName = [
		if _fullnameOverride != "" {_fullnameOverride},
		if _nameOverride != "" {_nameOverride},
		context.releaseName,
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
		for k, v in context.base if k == "releasePrefix" && v != null {v},
		"",
	][0]

	prefix: [
		if _releasePrefix == "-" {""},
		if _releasePrefix != "" {"\(_releasePrefix)-"},
		"\(_appName)-",
	][0]
}

// #ResourceKey derives the NXS map key from metadata.name by reversing
// helpers.app.fullname in nxs-universal-chart 3.2.5.
#ResourceKey: {
	#name: string & !=""

	let _prefix = #EffectivePrefix.prefix

	key: string & !=""
	if _prefix == "" {
		key: #name
	}
	if _prefix != "" && strings.HasPrefix(#name, _prefix) {
		key: strings.TrimPrefix(#name, _prefix)
	}
}
