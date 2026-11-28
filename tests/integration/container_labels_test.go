//go:build integration

package integration_test

import (
	"testing"

	. "github.com/CarlosHPlata/shrine/tests/integration/testutils"
)

func TestContainerLabels(t *testing.T) {
	s := NewDockerSuite(t, testTeam)

	s.Test("Application and Resource containers carry the stable shrine.* labels", func(tc *TestCase) {
		tc.StateDir = tc.TempDir()
		SeedSubnetState(tc)
		tc.ApplyTeams(fixturesPath("team")).AssertSuccess()
		tc.Deploy(fixturesPath("resources")).AssertSuccess()

		tc.AssertContainerLabels(testTeam+".whoami-res", map[string]string{
			"shrine.team":     testTeam,
			"shrine.resource": "whoami-res",
			"shrine.kind":     "Application",
		})
		tc.AssertContainerLabels(testTeam+".test-cache", map[string]string{
			"shrine.team":     testTeam,
			"shrine.resource": "test-cache",
			"shrine.kind":     "Resource",
		})
	})
}
