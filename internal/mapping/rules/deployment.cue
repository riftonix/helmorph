package nxs

import (
	"list"
	"strings"
)

input: {
	apiVersion: "apps/v1"
	kind:       "Deployment"
	metadata: name: string & !=""
	spec: {
		replicas: int
		template: spec: containers: [{
			name:  string & !=""
			image: string & =~"^([^@]+/)?[^/:@]+:[^/:@]+$"
		}]
	}
}

#targetDeploymentKey: (#ResourceKey & {#name: input.metadata.name}).key

let _baseDeployments = [
	for k, v in context.base if k == "deployments" && v != null {v},
	{},
][0]

let _baseTargetDisabled = [
	for k, v in _baseDeployments if k == #targetDeploymentKey && v != null {
		[for dk, dv in v if dk == "disabled" && dv == true {true}, false][0]
	},
	false,
][0]

output: deployments: "\(#targetDeploymentKey)": {
	if _baseTargetDisabled {
		disabled: false
	}
	replicas: input.spec.replicas
	containers: {
		for container in input.spec.template.spec.containers {
			"\(container.name)": {
				let parts = strings.Split(container.image, ":")
				image:    strings.Join(list.Take(parts, len(parts)-1), ":")
				imageTag: parts[len(parts)-1]
			}
		}
	}
}
