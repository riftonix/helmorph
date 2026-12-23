package nxs

import (
	"list"
	"strings"
)

// #ContainerInput strictly enumerates container fields supported by
// nxs-universal-chart helpers.pod. Any additional unsupported field
// causes CUE validation to fail so the workload routes to extraDeploy.
#ContainerInput: close({
	name:                      string & !=""
	image:                     string & =~"^([^@]+/)?[^/:@]+:[^/:@]+(@[A-Za-z0-9]+([+._-][A-Za-z0-9]+)*:[0-9a-fA-F]{32,})?$"
	imagePullPolicy?:          string
	restartPolicy?:            string
	terminationMessagePath?:   string
	terminationMessagePolicy?: string
	stdin?:                    bool
	tty?:                      bool
	securityContext?: {...}
	command?: [...string]
	args?: [...string]
	env?: [...{...}]
	envFrom?: [...{...}]
	ports?: [...{...}]
	lifecycle?:      {...}
	startupProbe?:   {...}
	livenessProbe?:  {...}
	readinessProbe?: {...}
	resources?:      {...}
	volumeMounts?: [...{...}]
})

// #MapContainerFields maps a single validated #ContainerInput to NXS container fields.
#MapContainerFields: {
	#in: #ContainerInput

	// Split the name and tag before the digest, which has its own colon.
	let _taggedName = strings.Split(#in.image, "@")[0]
	let _parts = strings.Split(_taggedName, ":")
	let _image = strings.Join(list.Take(_parts, len(_parts)-1), ":")

	out: {
		image:    _image
		imageTag: strings.TrimPrefix(#in.image, _image+":")
		for k, v in #in {
			if k == "imagePullPolicy" {
				if v != "IfNotPresent" {
					imagePullPolicy: v
				}
			}
			if k == "restartPolicy" {
				if v != "" {
					restartPolicy: v
				}
			}
			if k == "terminationMessagePath" {
				if v != "" {
					terminationMessagePath: v
				}
			}
			if k == "terminationMessagePolicy" {
				if v != "" {
					terminationMessagePolicy: v
				}
			}
			if k == "stdin" {
				if v == true {
					stdin: true
				}
			}
			if k == "tty" {
				if v == true {
					tty: true
				}
			}
			if k == "securityContext" {
				if len(v) > 0 {
					securityContext: v
				}
			}
			if k == "command" {
				if len(v) > 0 {
					command: v
				}
			}
			if k == "args" {
				if len(v) > 0 {
					args: v
				}
			}
			if k == "env" {
				if len(v) > 0 {
					env: v
				}
			}
			if k == "envFrom" {
				if len(v) > 0 {
					envFrom: v
				}
			}
			if k == "ports" {
				if len(v) > 0 {
					ports: v
				}
			}
			if k == "lifecycle" {
				if len(v) > 0 {
					lifecycle: v
				}
			}
			if k == "startupProbe" {
				if len(v) > 0 {
					startupProbe: v
				}
			}
			if k == "livenessProbe" {
				if len(v) > 0 {
					livenessProbe: v
				}
			}
			if k == "readinessProbe" {
				if len(v) > 0 {
					readinessProbe: v
				}
			}
			if k == "resources" {
				if len(v) > 0 {
					resources: v
				}
			}
			if k == "volumeMounts" {
				if len(v) > 0 {
					volumeMounts: v
				}
			}
		}
	}
}

// #MapContainerList maps a slice of containers into either an idiomatic NXS map
// (when names are unique and already sorted alphabetically) or a slice (to
// preserve explicit non-alphabetical container order).
#MapContainerList: {
	#containers: [...#ContainerInput]

	let _names = [for c in #containers {c.name}]
	let _sorted = list.SortStrings(_names)
	let _uniqueNames = {for n in _names {"\(n)": true}}
	let _isSortedUnique = _names == _sorted && len(_uniqueNames) == len(_names)

	if _isSortedUnique {
		out: {
			for c in #containers {
				"\(c.name)": (#MapContainerFields & {#in: c}).out
			}
		}
	}
	if !_isSortedUnique {
		out: [
			for c in #containers {
				name: c.name
				(#MapContainerFields & {#in: c}).out
			},
		]
	}
}

// #PodSpecInput strictly enumerates PodSpec fields supported by
// nxs-universal-chart helpers.pod.
#PodSpecInput: close({
	serviceAccountName?:           string
	automountServiceAccountToken?: bool
	enableServiceLinks?:           bool
	hostAliases?: [...{...}]
	affinity?: {...}
	topologySpreadConstraints?: [...{...}]
	priorityClassName?: string
	dnsPolicy?:         string
	dnsConfig?:         {...}
	restartPolicy?:     string
	nodeSelector?:      [string]: string
	tolerations?: [...{...}]
	securityContext?: {...}
	imagePullSecrets?: [...{...}]
	terminationGracePeriodSeconds?: int
	initContainers?: [...#ContainerInput]
	containers: [...#ContainerInput] & [_, ...]
	volumes?: [...{...}]
})

// #MapPodSpecFields maps a validated #PodSpecInput to NXS workload fields.
#MapPodSpecFields: {
	#in: #PodSpecInput

	out: {
		for k, v in #in {
			if k == "serviceAccountName" {
				if v != "" {
					serviceAccountName: v
				}
			}
			if k == "automountServiceAccountToken" {
				automountServiceAccountToken: v
			}
			if k == "enableServiceLinks" {
				enableServiceLinks: v
			}
			if k == "hostAliases" {
				if len(v) > 0 {
					hostAliases: v
				}
			}
			if k == "affinity" {
				if len(v) > 0 {
					affinity: v
				}
			}
			if k == "topologySpreadConstraints" {
				if len(v) > 0 {
					topologySpreadConstraints: v
				}
			}
			if k == "priorityClassName" {
				if v != "" {
					priorityClassName: v
				}
			}
			if k == "dnsPolicy" {
				if v != "" {
					dnsPolicy: v
				}
			}
			if k == "dnsConfig" {
				if len(v) > 0 {
					dnsConfig: v
				}
			}
			if k == "restartPolicy" {
				if v != "" {
					restartPolicy: v
				}
			}
			if k == "nodeSelector" {
				if len(v) > 0 {
					nodeSelector: v
				}
			}
			if k == "tolerations" {
				if len(v) > 0 {
					tolerations: v
				}
			}
			if k == "securityContext" {
				if len(v) > 0 {
					securityContext: v
				}
			}
			if k == "imagePullSecrets" {
				if len(v) > 0 {
					extraImagePullSecrets: v
				}
			}
			if k == "terminationGracePeriodSeconds" {
				terminationGracePeriodSeconds: v
			}
			if k == "initContainers" {
				if len(v) > 0 {
					initContainers: (#MapContainerList & {#containers: v}).out
				}
			}
			if k == "volumes" {
				if len(v) > 0 {
					extraVolumes: v
				}
			}
		}
		containers: (#MapContainerList & {#containers: #in.containers}).out
	}
}
