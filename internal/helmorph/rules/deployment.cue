package native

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

output: {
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
