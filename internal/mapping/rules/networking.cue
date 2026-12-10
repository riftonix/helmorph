package nxs

// #ServicePortInput strictly enumerates Service port fields supported by NXS 3.2.5 svc.yml.
#ServicePortInput: close({
	name?:       string
	protocol?:   string
	port:        int
	targetPort?: int | string
	nodePort?:   int
})

// #MapService maps v1 Service to NXS services.<key>.
#MapService: {
	ctx: #Context
	in: close({
		apiVersion: "v1"
		kind:       "Service"
		metadata:   #CommonMetadata
		spec: close({
			clusterIP?:                     string
			type?:                          string
			loadBalancerIP?:                string
			loadBalancerClass?:             string
			allocateLoadBalancerNodePorts?: bool
			externalTrafficPolicy?:         string
			loadBalancerSourceRanges?: [...string]
			healthCheckNodePort?: int
			externalIPs?: [...string]
			ports: [...#ServicePortInput] & [_, ...]
			selector?: [string]: string
		})
	})

	section: "services"
	key:     (#ResourceKey & {"ctx": ctx, name: in.metadata.name}).key

	let _baseDisabled = (#BaseEntryDisabled & {#base: ctx.base, #section: section, #key: key}).result
	let _labels = (#StripManagedLabels & {#labels: (#OptMap & {#obj: in.metadata, #k: "labels"}).val}).result
	let _annotations = (#OptMap & {#obj: in.metadata, #k: "annotations"}).val
	let _selector = (#OptMap & {#obj: in.spec, #k: "selector"}).val
	let _extraSelector = (#ExtraSelectorLabels & {#ctx: ctx, #selector: _selector}).result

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
		for k, v in in.spec {
			if k == "clusterIP" {
				if v != "" {
					clusterIP: v
				}
			}
			if k == "type" {
				if v != "" {
					type: v
				}
			}
			if k == "loadBalancerIP" {
				if v != "" {
					loadBalancerIP: v
				}
			}
			if k == "loadBalancerClass" {
				if v != "" {
					loadBalancerClass: v
				}
			}
			if k == "allocateLoadBalancerNodePorts" {
				allocateLoadBalancerNodePorts: v
			}
			if k == "externalTrafficPolicy" {
				if v != "" {
					externalTrafficPolicy: v
				}
			}
			if k == "loadBalancerSourceRanges" {
				if len(v) > 0 {
					loadBalancerSourceRanges: v
				}
			}
			if k == "healthCheckNodePort" {
				healthCheckNodePort: v
			}
			if k == "externalIPs" {
				if len(v) > 0 {
					externalIPs: v
				}
			}
		}
		ports: [
			for p in in.spec.ports {
				for pk, pv in p {
					if pk == "name" {
						if pv != "" {
							name: pv
						}
					}
					if pk == "protocol" {
						if pv != "TCP" {
							protocol: pv
						}
					}
					if pk == "targetPort" {
						targetPort: pv
					}
					if pk == "nodePort" {
						nodePort: pv
					}
				}
				port: p.port
			},
		]
	}
}

// #IngressPathInput strictly enumerates networking.k8s.io/v1 Ingress path entries
// supported by NXS 3.2.5 ingress.yml.
#IngressPathInput: close({
	path?:     string
	pathType?: string
	backend: close({
		service: close({
			name: string & !=""
			port: close({
				number?: int
				name?:   string
			})
		})
	})
})

// #MapIngress maps networking.k8s.io/v1 Ingress to NXS ingresses.<key>.
#MapIngress: {
	ctx: #Context
	in: close({
		apiVersion: "networking.k8s.io/v1"
		kind:       "Ingress"
		metadata:   #CommonMetadata
		spec: close({
			ingressClassName?: string
			rules: [...close({
				host: string & !=""
				http: close({
					paths: [...#IngressPathInput] & [_, ...]
				})
			})] & [_, ...]
			tls?: [...{...}]
		})
	})

	section: "ingresses"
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
		for k, v in in.spec {
			if k == "ingressClassName" {
				if v != "" {
					ingressClassName: v
				}
			}
			if k == "tls" {
				if len(v) > 0 {
					extraTls: v
				}
			}
		}
		hosts: [
			for rule in in.spec.rules {
				hostname: rule.host
				paths: [
					for p in rule.http.paths {
						path: [for pk, pv in p if pk == "path" && pv != "" {pv}, "/"][0]
						for pk, pv in p if pk == "pathType" && pv != "" {
							pathType: pv
						}
						serviceName: (#ResourceKey & {"ctx": ctx, name: p.backend.service.name}).key
						for bpk, bpv in p.backend.service.port {
							if bpk == "number" {
								servicePort: bpv
							}
							if bpk == "name" {
								servicePort: bpv
							}
						}
					},
				]
			},
		]
	}
}

// #MapNetworkPolicy maps networking.k8s.io/v1 NetworkPolicy to NXS networkPolicies.<key>.
#MapNetworkPolicy: {
	ctx: #Context
	in: close({
		apiVersion: "networking.k8s.io/v1"
		kind:       "NetworkPolicy"
		metadata:   #CommonMetadata
		spec: close({
			podSelector: {...}
			policyTypes?: [...string]
			ingress?: [...{...}]
			egress?: [...{...}]
		})
	})

	section: "networkPolicies"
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
		podSelector: in.spec.podSelector
		for k, v in in.spec {
			if k == "policyTypes" {
				if len(v) > 0 {
					policyTypes: v
				}
			}
			if k == "ingress" {
				if len(v) > 0 {
					ingress: v
				}
			}
			if k == "egress" {
				if len(v) > 0 {
					egress: v
				}
			}
		}
	}
}
