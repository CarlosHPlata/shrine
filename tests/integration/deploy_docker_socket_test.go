//go:build integration

package integration_test

import (
	"testing"

	. "github.com/CarlosHPlata/shrine/tests/integration/testutils"
)

const (
	dockerSocket        = "/var/run/docker.sock"
	appWithDockerSocket = testTeam + ".whoami-socket"
	resWithDockerSocket = testTeam + ".cache-socket"
	appNoDockerSocket   = testTeam + ".whoami"
)

func TestDeployDockerSocket(t *testing.T) {
	s := NewDockerSuite(t, testTeam)

	// A team that allows the socket; the plain "team" fixture does not.
	allowed := func(tc *TestCase) {
		tc.StateDir = tc.TempDir()
		SeedSubnetState(tc)
		tc.ApplyTeams(fixturesPath("team-docker-socket")).AssertSuccess()
	}

	s.Test("an Application with dockerSocket: readOnly gets the socket mounted read-only", func(tc *TestCase) {
		allowed(tc)
		tc.Deploy(fixturesPath("docker-socket-app")).AssertSuccess()

		tc.AssertContainerRunning(appWithDockerSocket)
		tc.AssertContainerHasReadOnlyBindMount(appWithDockerSocket, dockerSocket, dockerSocket)
	})

	s.Test("a Resource with dockerSocket: readOnly gets the socket mounted read-only", func(tc *TestCase) {
		allowed(tc)
		tc.Deploy(fixturesPath("docker-socket-resource")).AssertSuccess()

		tc.AssertContainerRunning(resWithDockerSocket)
		tc.AssertContainerHasReadOnlyBindMount(resWithDockerSocket, dockerSocket, dockerSocket)
	})

	s.Test("a team without allowDockerSocket cannot deploy a workload that asks for the socket", func(tc *TestCase) {
		tc.StateDir = tc.TempDir()
		SeedSubnetState(tc)
		tc.ApplyTeams(fixturesPath("team")).AssertSuccess()

		tc.Deploy(fixturesPath("docker-socket-app")).
			AssertFailure().
			AssertStderrContains("whoami-socket").
			AssertStderrContains("allowDockerSocket")
		tc.AssertContainerNotExists(appWithDockerSocket)
	})

	s.Test("dry-run shows the docker socket mount", func(tc *TestCase) {
		allowed(tc)
		tc.Deploy(fixturesPath("docker-socket-app"), "--dry-run").
			AssertSuccess().
			AssertOutputContains("docker socket=/var/run/docker.sock (read-only)")
		tc.AssertContainerNotExists(appWithDockerSocket)
	})

	s.Test("adding dockerSocket recreates the container; an unchanged one is left alone; removing it recreates it without the mount", func(tc *TestCase) {
		allowed(tc)
		app := tc.CopyManifest(fixturesPath("basic", "app.yml"))
		tc.Deploy(app.Dir()).AssertSuccess()
		container := tc.WatchContainer(appNoDockerSocket)
		tc.AssertContainerHasNoBindMount(appNoDockerSocket, dockerSocket)

		app.Set("spec.dockerSocket", "readOnly")
		tc.Deploy(app.Dir()).AssertSuccess()
		container.AssertRecreated()
		tc.AssertContainerHasReadOnlyBindMount(appNoDockerSocket, dockerSocket, dockerSocket)

		tc.Deploy(app.Dir()).AssertSuccess()
		container.AssertNotRecreated()

		app.Remove("spec.dockerSocket")
		tc.Deploy(app.Dir()).AssertSuccess()
		container.AssertRecreated()
		tc.AssertContainerHasNoBindMount(appNoDockerSocket, dockerSocket)
	})
}
