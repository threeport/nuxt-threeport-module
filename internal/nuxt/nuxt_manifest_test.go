package nuxt

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// kindsIn returns the kind of every document in a multi-document YAML string,
// in order. Splitting on the separator is enough here because the manifest is
// built from structured objects, so no document body can contain one.
func kindsIn(t *testing.T, doc string) []string {
	t.Helper()

	var kinds []string
	for _, chunk := range strings.Split(doc, "\n---\n") {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		var parsed struct {
			Kind string `json:"kind"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(chunk), &parsed), "every document must be valid YAML")
		kinds = append(kinds, parsed.Kind)
	}

	return kinds
}

func countOf(items []string, want string) int {
	var n int
	for _, item := range items {
		if item == want {
			n++
		}
	}

	return n
}

// TestNuxtYaml_Resources covers the shape of a default deployment: just the
// application, unlike Django there is no database, storage, or migration job
// to render.
func TestNuxtYaml_Resources(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", nil, 2, "dev")
	require.NoError(t, err)

	kinds := kindsIn(t, doc)

	assert.Equal(t, 1, countOf(kinds, "Deployment"))
	assert.Equal(t, 1, countOf(kinds, "Service"))
	assert.NotContains(t, kinds, "PersistentVolumeClaim")
	assert.NotContains(t, kinds, "Job")
	assert.NotContains(t, kinds, "Secret", "EnvVars are rendered as plain env, not a generated secret")
}

// TestNuxtYaml_SecretEnvReference covers the contract between the manifest
// and the instance reconciler: the manifest references a Secret it does not
// create itself, so both sides have to derive the same name, and the
// reference must be mandatory - not "optional: true" - so a pod created
// before the reconciler has written the secret waits and retries rather than
// silently starting without values the definition expects it to have.
func TestNuxtYaml_SecretEnvReference(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", nil, 1, "dev")
	require.NoError(t, err)

	assert.Contains(t, doc, secretEnvName("myapp"), "the deployment has to reference the name the reconciler creates")
	assert.NotContains(t, doc, "optional: true", "the secret reference must be mandatory, not optional")
}

// TestNuxtYaml_NoNamespaceSet covers Threeport's namespace-assignment
// contract: the manifest must not pin a namespace, since Threeport assigns
// one per workload instance.
func TestNuxtYaml_NoNamespaceSet(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", nil, 1, "dev")
	require.NoError(t, err)

	assert.NotContains(t, doc, "namespace:")
}

// TestNuxtYaml_Replicas covers that the requested replica count reaches the
// Deployment rather than a fixed default.
func TestNuxtYaml_Replicas(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", nil, 4, "prod")
	require.NoError(t, err)

	deployment := documentOfKind(t, doc, "Deployment")
	require.NotEmpty(t, deployment)
	assert.Contains(t, deployment, "replicas: 4")
}

// TestNuxtYaml_EnvVarsPassThrough covers that arbitrary user-supplied
// EnvVars reach the container.
func TestNuxtYaml_EnvVarsPassThrough(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", map[string]string{
		"NUXT_PUBLIC_APP_NAME": "myapp",
	}, 1, "dev")
	require.NoError(t, err)

	assert.Contains(t, doc, "NUXT_PUBLIC_APP_NAME")
	assert.Contains(t, doc, "myapp")
}

// TestNuxtYaml_ReservedEnvVarsNotOverridden covers the collision the module
// has to prevent: a user-supplied NITRO_PORT would point the app at a
// different port than the Service and probes are wired to, breaking the
// deployment silently rather than with an error.
func TestNuxtYaml_ReservedEnvVarsNotOverridden(t *testing.T) {
	doc, err := nuxtYaml("myapp", "myorg/myapp:v1", map[string]string{
		"NITRO_PORT": "9999",
	}, 1, "dev")
	require.NoError(t, err)

	assert.NotContains(t, doc, "9999", "a reserved env var supplied by the user must be dropped, not applied")
	assert.Equal(t, 1, strings.Count(doc, "NITRO_PORT"), "the fixed value must appear exactly once, not duplicated")
}

// TestDecodeEnvVars covers the nil/empty-input case: an EnvVars column that
// was never set must decode to an empty map, not an error, since it is an
// optional field.
func TestDecodeEnvVars(t *testing.T) {
	empty, err := decodeEnvVars(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	decoded, err := decodeEnvVars([]byte(`{"FOO":"bar"}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"FOO": "bar"}, decoded)
}

// documentOfKind returns the first document in a multi-document YAML string
// with the given kind.
func documentOfKind(t *testing.T, doc string, kind string) string {
	t.Helper()

	for _, chunk := range strings.Split(doc, "\n---\n") {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		var parsed struct {
			Kind string `json:"kind"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(chunk), &parsed))
		if parsed.Kind == kind {
			return chunk
		}
	}

	return ""
}
