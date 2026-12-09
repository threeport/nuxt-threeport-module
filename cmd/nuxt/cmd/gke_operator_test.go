package cmd

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The plugin is run by a person, who acts on a GKE cluster with their own
// gcloud login. Threeport holds a process that does not say so to the
// controllers' policy, which never uses a gcloud login, so every command that
// reaches the GKE cluster of a genesis control plane, whose GCP provider stores
// no credentials, fails. `tptctl nuxt install` failed this way against
// threeport v0.7.0-rc.10 (#9). tptctl starts each plugin as a separate process,
// so its own declaration does not reach the plugin.
//
// The install job a control plane runs from the plugin image is a control plane
// component, not a person, so it must keep the controller policy. The job
// announces itself with the ModuleInstallJobEnv environment variable.
//
// Threeport does not expose which kind of caller a process declared, so this
// checks the source of Execute, as tptctl's own test does.
func TestPluginAuthenticatesToGkeAsAnOperator(t *testing.T) {
	src, err := os.ReadFile("root.go")
	if err != nil {
		t.Fatal(err)
	}
	execute := regexp.MustCompile(`func Execute\(\) \{[\s\S]*?\n}`).FindString(string(src))
	if execute == "" {
		t.Fatal("Execute not found in root.go")
	}

	declare := strings.Index(execute, "kube.AuthenticateToGkeAsOperator()")
	guard := strings.Index(execute, "ModuleInstallJobEnv")
	run := strings.Index(execute, "rootCmd.Execute()")

	if declare < 0 {
		t.Fatal("Execute does not call kube.AuthenticateToGkeAsOperator(), so the plugin runs as a controller")
	}
	if run < 0 {
		t.Fatal("Execute does not run rootCmd")
	}
	if declare > run {
		t.Error("Execute calls kube.AuthenticateToGkeAsOperator() after running a command, which is too late")
	}
	if guard < 0 || guard > declare {
		t.Error("Execute does not check ModuleInstallJobEnv before declaring an operator, so the in-cluster install job would be declared a person")
	}
}
