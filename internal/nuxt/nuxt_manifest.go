package nuxt

import (
	"encoding/json"
	"fmt"
	"sort"

	kube "github.com/threeport/threeport/pkg/kube/v0"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	// nuxtPort is the port Nitro's node-server listens on. qleet-portal's
	// Dockerfile fixes NITRO_PORT=3000 and its Kubernetes manifests hard-code
	// the same value; this module does the same rather than making it
	// configurable, so the container port, service port, and probes can
	// never drift from each other.
	nuxtPort = 3000
)

// reservedEnvVars are the Nitro listener/runtime env vars the module sets
// itself. User-supplied EnvVars entries with these keys are dropped rather
// than applied: letting a user override NITRO_PORT, for instance, would
// silently break the Service and probes, which are wired to nuxtPort.
var reservedEnvVars = map[string]bool{
	"NITRO_HOST": true,
	"NITRO_PORT": true,
	"NODE_ENV":   true,
}

// nuxtYaml returns a YAML manifest for a Nuxt application: a Deployment and a
// Service. No database, no migration job - unlike Django, Nuxt has neither.
//
// No namespace is set on either object: Threeport assigns one per workload
// instance.
func nuxtYaml(
	definitionName string,
	image string,
	envVars map[string]string,
	replicas int,
	environment string,
) (string, error) {
	var yamlDoc string
	var err error

	labels := map[string]interface{}{
		"app.kubernetes.io/name":       definitionName,
		"app.kubernetes.io/managed-by": "nuxt-threeport-module",
		"environment":                  environment,
	}

	// Fixed Nitro listener env first, then user EnvVars layered on top,
	// skipping anything that collides with a reserved key. Sorted by key so
	// the rendered manifest is deterministic across reconcile passes - a map
	// iterates in random order in Go, and this YAML is diffed/read by
	// humans.
	env := []interface{}{
		map[string]interface{}{"name": "NITRO_HOST", "value": "0.0.0.0"},
		map[string]interface{}{"name": "NITRO_PORT", "value": fmt.Sprintf("%d", nuxtPort)},
		map[string]interface{}{"name": "NODE_ENV", "value": "production"},
	}
	keys := make([]string, 0, len(envVars))
	for k := range envVars {
		if reservedEnvVars[k] {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, map[string]interface{}{"name": k, "value": envVars[k]})
	}

	deployment := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]interface{}{
				"name":   definitionName,
				"labels": labels,
			},
			"spec": map[string]interface{}{
				"replicas": replicas,
				"strategy": map[string]interface{}{
					"type": "RollingUpdate",
					"rollingUpdate": map[string]interface{}{
						"maxSurge":       1,
						"maxUnavailable": 0,
					},
				},
				"selector": map[string]interface{}{"matchLabels": labels},
				"template": map[string]interface{}{
					"metadata": map[string]interface{}{"labels": labels},
					"spec": map[string]interface{}{
						"securityContext": map[string]interface{}{
							"runAsNonRoot": true,
							"runAsUser":    1000,
							"runAsGroup":   1000,
						},
						"containers": []interface{}{
							map[string]interface{}{
								"name":  "nuxt",
								"image": image,
								"ports": []interface{}{
									map[string]interface{}{
										"name":          "http",
										"containerPort": nuxtPort,
										"protocol":      "TCP",
									},
								},
								"env": env,
								// SecretEnvVars lives on the instance, not the
								// definition this manifest is rendered for, so it
								// can't be inlined here the way EnvVars is - this
								// reference is unconditional and the same across
								// every instance of this definition; each
								// instance's own reconciler creates a Secret by
								// this exact name in its own namespace (see
								// internal/nuxt/secret.go). No "optional: true":
								// the pod is meant to sit in
								// CreateContainerConfigError until that secret
								// exists, then start automatically once it does,
								// rather than silently start without values the
								// definition expects it to have.
								"envFrom": []interface{}{
									map[string]interface{}{
										"secretRef": map[string]interface{}{
											"name": secretEnvName(definitionName),
										},
									},
								},
								"readinessProbe": map[string]interface{}{
									"httpGet": map[string]interface{}{
										"path": "/",
										"port": "http",
									},
									"initialDelaySeconds": 5,
									"periodSeconds":       5,
									"timeoutSeconds":      3,
								},
								"livenessProbe": map[string]interface{}{
									"httpGet": map[string]interface{}{
										"path": "/",
										"port": "http",
									},
									"initialDelaySeconds": 20,
									"periodSeconds":       20,
									"timeoutSeconds":      5,
									"failureThreshold":    3,
								},
								"resources": map[string]interface{}{
									"requests": map[string]interface{}{
										"cpu":    "100m",
										"memory": "192Mi",
									},
									"limits": map[string]interface{}{
										"memory": "768Mi",
									},
								},
								"securityContext": map[string]interface{}{
									"allowPrivilegeEscalation": false,
									"capabilities": map[string]interface{}{
										"drop": []interface{}{"ALL"},
									},
									"readOnlyRootFilesystem": true,
								},
								"volumeMounts": []interface{}{
									map[string]interface{}{
										"name":      "tmp",
										"mountPath": "/tmp",
									},
								},
							},
						},
						"volumes": []interface{}{
							map[string]interface{}{
								"name":     "tmp",
								"emptyDir": map[string]interface{}{},
							},
						},
					},
				},
			},
		},
	}
	yamlDoc, err = kube.AppendObjectToYamlDoc(deployment, yamlDoc)
	if err != nil {
		return yamlDoc, fmt.Errorf("failed to append deployment to YAML manifest: %w", err)
	}

	service := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "v1",
			"kind":       "Service",
			"metadata": map[string]interface{}{
				"name":   definitionName,
				"labels": labels,
			},
			"spec": map[string]interface{}{
				"selector": labels,
				"ports": []interface{}{
					map[string]interface{}{
						"name":       "http",
						"port":       nuxtPort,
						"targetPort": "http",
						"protocol":   "TCP",
					},
				},
			},
		},
	}
	yamlDoc, err = kube.AppendObjectToYamlDoc(service, yamlDoc)
	if err != nil {
		return yamlDoc, fmt.Errorf("failed to append service to YAML manifest: %w", err)
	}

	return yamlDoc, nil
}

// decodeEnvVars unmarshals a definition's EnvVars JSON column into a plain
// map, treating nil/empty as no vars rather than an error.
func decodeEnvVars(raw []byte) (map[string]string, error) {
	if len(raw) == 0 {
		return map[string]string{}, nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("failed to unmarshal EnvVars: %w", err)
	}
	return m, nil
}
