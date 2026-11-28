package planner

import (
	"errors"
	"strings"
	"testing"

	"github.com/CarlosHPlata/shrine/internal/config"
	"github.com/CarlosHPlata/shrine/internal/manifest"
)

// MockStore implements state.TeamStore for testing
type MockStore struct {
	Teams map[string]*manifest.TeamManifest
}

func (m *MockStore) SaveTeam(team *manifest.TeamManifest) error { return nil }
func (m *MockStore) LoadTeam(name string) (*manifest.TeamManifest, error) {
	team, ok := m.Teams[name]
	if !ok {
		return nil, errors.New("team not found")
	}
	return team, nil
}
func (m *MockStore) ListTeams() ([]*manifest.TeamManifest, error) { return nil, nil }
func (m *MockStore) DeleteTeam(name string) error                 { return nil }

func TestResolve(t *testing.T) {
	// Setup standard team
	teamA := &manifest.TeamManifest{
		Metadata: manifest.Metadata{Name: "team-a"},
		Spec: manifest.TeamSpec{
			Quotas: manifest.Quotas{
				MaxApps:              2,
				MaxResources:         1,
				AllowedResourceTypes: []string{"postgres"},
			},
		},
	}

	store := &MockStore{
		Teams: map[string]*manifest.TeamManifest{
			"team-a": teamA,
			"team-b": {Metadata: manifest.Metadata{Name: "team-b"}},
		},
	}

	t.Run("successful resolution", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Dependencies: []manifest.Dependency{
								{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-a"},
							},
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-a"},
					Spec:     manifest.ResourceSpec{Type: "postgres"},
				},
			},
		}

		errs := Resolve(set, store, nil)
		if len(errs) > 0 {
			t.Errorf("expected no errors, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing dependency", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Dependencies: []manifest.Dependency{
								{Kind: manifest.ResourceKind, Name: "nonexistent", Owner: "team-a"},
							},
						},
					},
				},
			},
			Resources: make(map[string]*manifest.ResourceManifest),
		}

		errs := Resolve(set, store, nil)
		if len(errs) == 0 {
			t.Error("expected missing dependency error, got none")
		}
	})

	t.Run("access denied", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Dependencies: []manifest.Dependency{
								{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-b"},
							},
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-b", Access: []string{"team-c"}},
					Spec:     manifest.ResourceSpec{Type: "postgres"},
				},
			},
		}

		errs := Resolve(set, store, nil)
		if len(errs) == 0 {
			t.Error("expected access denied error, got none")
		}
	})

	t.Run("access granted", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Dependencies: []manifest.Dependency{
								{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-b"},
							},
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-b", Access: []string{"team-a"}},
					Spec:     manifest.ResourceSpec{ContainerSpec: manifest.ContainerSpec{Networking: manifest.Networking{ExposeToPlatform: true}}, Type: "postgres"},
				},
			},
		}

		errs := Resolve(set, store, nil)
		if len(errs) > 0 {
			t.Errorf("expected no errors, got %d: %v", len(errs), errs)
		}
	})

	t.Run("resource owner mismatch", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Dependencies: []manifest.Dependency{
								{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-a"}, // Specifies team-a
							},
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-b"}, // Actual is team-b
				},
			},
		}

		errs := Resolve(set, store, nil)
		found := false
		for _, err := range errs {
			if strings.Contains(err.Error(), "owned by \"team-b\", but manifest specifies owner \"team-a\"") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected owner mismatch error, got: %v", errs)
		}
	})

	t.Run("max apps quota exceeded", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"}},
				"app2": {Metadata: manifest.Metadata{Name: "app2", Owner: "team-a"}},
				"app3": {Metadata: manifest.Metadata{Name: "app3", Owner: "team-a"}},
			},
		}

		errs := Resolve(set, store, nil)
		found := false
		for _, err := range errs {
			if strings.Contains(err.Error(), "exceeds MaxApps quota") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected MaxApps quota error, got: %v", errs)
		}
	})

	t.Run("disallowed resource type", func(t *testing.T) {
		set := &ManifestSet{
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-a"},
					Spec:     manifest.ResourceSpec{Type: "mysql"}, // team-a only allows postgres
				},
			},
		}

		errs := Resolve(set, store, nil)
		found := false
		for _, err := range errs {
			if strings.Contains(err.Error(), "not allowed by quota") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected disallowed type error, got: %v", errs)
		}
	})

	t.Run("valueFrom validation", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Env: []manifest.EnvVar{
								{Name: "DB_URL", ValueFrom: "resource.db1.url"},       // Valid
								{Name: "INVALID_FMT", ValueFrom: "resource.db1"},      // Invalid format
								{Name: "WRONG_PREFIX", ValueFrom: "config.db1.url"},   // Wrong prefix
								{Name: "MISSING_RES", ValueFrom: "resource.db2.url"},  // Missing resource
								{Name: "MISSING_OUT", ValueFrom: "resource.db1.host"}, // Missing output
								{Name: "VALID_APP", ValueFrom: "application.worker.host"},
								{Name: "INVALID_APP_OUT", ValueFrom: "application.worker.url"},
								{Name: "MISSING_APP", ValueFrom: "application.ghost.host"},
							},
						},
					},
				},
				"worker": {
					Metadata: manifest.Metadata{Name: "worker", Owner: "team-a"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-a"},
					Spec: manifest.ResourceSpec{
						Outputs: []manifest.Output{{Name: "url"}},
					},
				},
			},
		}

		errs := Resolve(set, store, nil)

		// Absent-target cases (MISSING_RES, MISSING_APP) are no longer reported
		// by Resolve — enrichment owns those and emits *EnrichmentError instead
		// (FR-010, Q2). Resolve still flags format errors and bad-output refs.
		expectedErrors := []string{
			"invalid valueFrom format \"resource.db1\"",
			"invalid valueFrom format \"config.db1.url\"",
			"references non-existent output \"host\" on resource \"db1\"",
			"application \"worker\" has no built-in output \"url\" (only host and port are supported)",
		}

		for _, expected := range expectedErrors {
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), expected) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected error containing %q, but not found in: %v", expected, errs)
			}
		}
	})

	t.Run("template variable validation", func(t *testing.T) {
		set := &ManifestSet{
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-a"},
					Spec: manifest.ResourceSpec{
						ContainerSpec: manifest.ContainerSpec{
							Port: 5432,
						},
						Type:    "postgres",
						Version: "16",
						Outputs: []manifest.Output{
							{Name: "host"},
							{Name: "port"},
							{Name: "password", Generated: true},
							// Valid: references siblings + built-ins.
							{Name: "url", Template: "{{.team}}/{{.name}}://{{.host}}:{{.port}}:{{.password}}"},
							// Invalid: references unknown variable.
							{Name: "bad", Template: "{{.missing}}"},
							// Invalid: syntax error.
							{Name: "broken", Template: "{{.host"},
						},
					},
				},
			},
		}

		errs := Resolve(set, store, nil)

		expectedErrors := []string{
			"template output \"bad\" references unknown variable \"missing\"",
			"template output \"broken\" has invalid syntax",
		}
		for _, expected := range expectedErrors {
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), expected) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected error containing %q, got: %v", expected, errs)
			}
		}
	})

	t.Run("env template variable validation", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app1": {
					Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Env: []manifest.EnvVar{
								{Name: "LITERAL", Value: "a"},
								{Name: "REF", ValueFrom: "resource.db1.url"},
								// Valid: references literal, valueFrom, sibling template, and built-ins.
								{Name: "T1", Template: "http://{{.LITERAL}}:{{.REF}}/{{.T1}}"}, // T1 can ref itself? Wait, validateEnvTemplates doesn't check for cycles yet.
								{Name: "T2", Template: "{{.team}}-{{.name}}"},
								// Invalid: unknown variable.
								{Name: "BAD", Template: "{{.ghost}}"},
								// Invalid: syntax error.
								{Name: "BROKEN", Template: "{{.host"},
							},
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"db1": {
					Metadata: manifest.Metadata{Name: "db1", Owner: "team-a"},
					Spec: manifest.ResourceSpec{
						Outputs: []manifest.Output{{Name: "url"}},
					},
				},
			},
		}

		errs := Resolve(set, store, nil)

		expectedErrors := []string{
			"template env \"BAD\" references unknown variable \"ghost\"",
			"template env \"BROKEN\" has invalid syntax",
		}
		for _, expected := range expectedErrors {
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), expected) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected error containing %q, got: %v", expected, errs)
			}
		}
	})
	t.Run("application dependencies", func(t *testing.T) {
		t.Run("same-team app dep", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-a"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-a"},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			if len(errs) > 0 {
				t.Errorf("expected no errors, got: %v", errs)
			}
		})

		t.Run("cross-team with access", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-b"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-b", Access: []string{"team-a"}},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80, Networking: manifest.Networking{ExposeToPlatform: true}}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			if len(errs) > 0 {
				t.Errorf("expected no errors, got: %v", errs)
			}
		})

		t.Run("cross-team access denied", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-b"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-b"},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "does not have access to application \"worker\"") {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected access denied error, got: %v", errs)
			}
		})

		t.Run("missing application", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "ghost", Owner: "team-a"},
								},
							},
						},
					},
				},
			}
			errs := Resolve(set, store, nil)
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "depends on missing application \"ghost\"") {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected missing application error, got: %v", errs)
			}
		})

		t.Run("owner mismatch", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-b"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-a"},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "application \"worker\" owned by \"team-a\", but manifest specifies owner \"team-b\"") {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected owner mismatch error, got: %v", errs)
			}
		})

		t.Run("cross-team unreachable", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-b"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-b", Access: []string{"team-a"}},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80, Networking: manifest.Networking{ExposeToPlatform: false}}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "is not reachable cross-team") {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected reachability error, got: %v", errs)
			}
		})

		t.Run("cross-team unauthorized but reachable", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"aterrizar": {
						Metadata: manifest.Metadata{Name: "aterrizar", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ApplicationKind, Name: "worker", Owner: "team-b"},
								},
							},
						},
					},
					"worker": {
						Metadata: manifest.Metadata{Name: "worker", Owner: "team-b", Access: []string{"team-c"}},
						Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80, Networking: manifest.Networking{ExposeToPlatform: true}}},
					},
				},
			}
			errs := Resolve(set, store, nil)
			hasAccessErr := false
			hasReachErr := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "does not have access") {
					hasAccessErr = true
				}
				if strings.Contains(err.Error(), "is not reachable cross-team") {
					hasReachErr = true
				}
			}
			if !hasAccessErr {
				t.Errorf("expected access error, got: %v", errs)
			}
			if hasReachErr {
				t.Errorf("expected no reachability error (since reachable), got: %v", errs)
			}
		})
	})

	t.Run("resource reachability", func(t *testing.T) {
		t.Run("cross-team resource unreachable", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"app1": {
						Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-b"},
								},
							},
						},
					},
				},
				Resources: map[string]*manifest.ResourceManifest{
					"db1": {
						Metadata: manifest.Metadata{Name: "db1", Owner: "team-b", Access: []string{"team-a"}},
						Spec:     manifest.ResourceSpec{ContainerSpec: manifest.ContainerSpec{Networking: manifest.Networking{ExposeToPlatform: false}}, Type: "postgres"},
					},
				},
			}
			errs := Resolve(set, store, nil)
			found := false
			for _, err := range errs {
				if strings.Contains(err.Error(), "is not reachable cross-team") {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected reachability error, got: %v", errs)
			}
		})

		t.Run("cross-team resource reachable", func(t *testing.T) {
			set := &ManifestSet{
				Applications: map[string]*manifest.ApplicationManifest{
					"app1": {
						Metadata: manifest.Metadata{Name: "app1", Owner: "team-a"},
						Spec: manifest.ApplicationSpec{
							ContainerSpec: manifest.ContainerSpec{
								Dependencies: []manifest.Dependency{
									{Kind: manifest.ResourceKind, Name: "db1", Owner: "team-b"},
								},
							},
						},
					},
				},
				Resources: map[string]*manifest.ResourceManifest{
					"db1": {
						Metadata: manifest.Metadata{Name: "db1", Owner: "team-b", Access: []string{"team-a"}},
						Spec:     manifest.ResourceSpec{ContainerSpec: manifest.ContainerSpec{Networking: manifest.Networking{ExposeToPlatform: true}}, Type: "postgres"},
					},
				},
			}
			errs := Resolve(set, store, nil)
			if len(errs) > 0 {
				t.Errorf("expected no errors, got: %v", errs)
			}
		})
	})
	t.Run("app and resource can share name", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"shared-name": {
					Metadata: manifest.Metadata{Name: "shared-name", Owner: "team-a"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"shared-name": {
					Metadata: manifest.Metadata{Name: "shared-name", Owner: "team-a"},
					Spec:     manifest.ResourceSpec{Type: "postgres"},
				},
			},
		}

		errs := Resolve(set, store, nil)
		// Should succeed, no "name collision" error
		for _, err := range errs {
			if strings.Contains(err.Error(), "name collision") {
				t.Errorf("unexpected name collision error: %v", err)
			}
		}
	})

	t.Run("metadata name mismatch", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"key-a": {
					Metadata: manifest.Metadata{Name: "mismatch-a", Owner: "team-a"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80}},
				},
			},
		}

		errs := Resolve(set, store, nil)
		found := false
		for _, err := range errs {
			if strings.Contains(err.Error(), "application \"key-a\" has metadata name mismatch: \"mismatch-a\"") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected metadata mismatch error, got: %v", errs)
		}
	})
}

func TestResolve_ExportAllowlist(t *testing.T) {
	store := &MockStore{Teams: map[string]*manifest.TeamManifest{
		"team-a": {Metadata: manifest.Metadata{Name: "team-a"}},
	}}

	newSet := func(consumerEnv []manifest.EnvVar) *ManifestSet {
		return &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"api": {
					Metadata: manifest.Metadata{Name: "api", Owner: "team-a"},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{
							Image:        "img",
							Port:         80,
							Dependencies: []manifest.Dependency{{Kind: manifest.ResourceKind, Name: "pg", Owner: "team-a"}},
							Env:          consumerEnv,
						},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"pg": {
					Metadata: manifest.Metadata{Name: "pg", Owner: "team-a"},
					Spec: manifest.ResourceSpec{
						ContainerSpec: manifest.ContainerSpec{
							Env: []manifest.EnvVar{
								{Name: "POSTGRES_PASSWORD", Generated: true},
								{Name: "POSTGRES_DB", Value: "app"},
							},
						},
						Type:    "postgres",
						Version: "16",
						Outputs: []manifest.Output{{Name: "POSTGRES_DB"}}, // only DB is exported
					},
				},
			},
		}
	}

	t.Run("exported key resolves", func(t *testing.T) {
		set := newSet([]manifest.EnvVar{{Name: "DB", ValueFrom: "resource.pg.POSTGRES_DB"}})
		if errs := Resolve(set, store, nil); len(errs) > 0 {
			t.Errorf("expected no errors for exported key, got: %v", errs)
		}
	})

	t.Run("un-exported env var is rejected", func(t *testing.T) {
		set := newSet([]manifest.EnvVar{{Name: "PW", ValueFrom: "resource.pg.POSTGRES_PASSWORD"}})
		errs := Resolve(set, store, nil)
		if !errorsContain(errs, `references non-existent output "POSTGRES_PASSWORD" on resource "pg"`) {
			t.Errorf("expected allowlist rejection, got: %v", errs)
		}
	})
}

func TestResolve_DockerSocket(t *testing.T) {
	store := &MockStore{Teams: map[string]*manifest.TeamManifest{
		"team-a": {
			Metadata: manifest.Metadata{Name: "team-a"},
			Spec:     manifest.TeamSpec{Quotas: manifest.Quotas{AllowDockerSocket: true}},
		},
		"team-b": {Metadata: manifest.Metadata{Name: "team-b"}},
	}}

	newSet := func(owner, dockerSocket string) *ManifestSet {
		return &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"web": {
					Metadata: manifest.Metadata{Name: "web", Owner: owner},
					Spec: manifest.ApplicationSpec{
						ContainerSpec: manifest.ContainerSpec{Image: "img", Port: 80, DockerSocket: dockerSocket},
					},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{
				"agent": {
					Metadata: manifest.Metadata{Name: "agent", Owner: owner},
					Spec: manifest.ResourceSpec{
						ContainerSpec: manifest.ContainerSpec{DockerSocket: dockerSocket},
						Type:          "postgres",
						Version:       "16",
					},
				},
			},
		}
	}

	t.Run("allowed team passes for app and resource", func(t *testing.T) {
		if errs := Resolve(newSet("team-a", manifest.DockerSocketReadOnly), store, nil); len(errs) > 0 {
			t.Errorf("expected no errors for allowed team, got: %v", errs)
		}
	})

	t.Run("team without permission fails and names the workload", func(t *testing.T) {
		errs := Resolve(newSet("team-b", manifest.DockerSocketReadOnly), store, nil)
		for _, want := range []string{
			`team "team-b": app "web" uses spec.dockerSocket, which the team does not allow (set quotas.allowDockerSocket: true)`,
			`team "team-b": resource "agent" uses spec.dockerSocket, which the team does not allow (set quotas.allowDockerSocket: true)`,
		} {
			if !errorsContain(errs, want) {
				t.Errorf("expected error %q, got: %v", want, errs)
			}
		}
	})

	t.Run("workloads without dockerSocket are unaffected", func(t *testing.T) {
		if errs := Resolve(newSet("team-b", ""), store, nil); len(errs) > 0 {
			t.Errorf("expected no errors without dockerSocket, got: %v", errs)
		}
	})
}

func TestValidateRegistryImages(t *testing.T) {
	registries := []config.RegistryConfig{
		{Host: "192.168.1.1:3000", Alias: "myregistry"},
	}

	t.Run("plain image passes with no registries", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app": {
					Metadata: manifest.Metadata{Name: "app", Owner: "team"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "nginx:latest", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{},
		}
		errs := validateRegistryImages(set, nil)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got: %v", errs)
		}
	})

	t.Run("reg: alias in app resolves against config", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app": {
					Metadata: manifest.Metadata{Name: "app", Owner: "team"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "reg:myregistry/postgres:15", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got: %v", errs)
		}
	})

	t.Run("reg: alias in resource resolves against config", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{},
			Resources: map[string]*manifest.ResourceManifest{
				"db": {
					Metadata: manifest.Metadata{Name: "db", Owner: "team"},
					Spec:     manifest.ResourceSpec{ContainerSpec: manifest.ContainerSpec{Image: "reg:myregistry/postgres:15"}},
				},
			},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got: %v", errs)
		}
	})

	t.Run("unknown alias in app returns error", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app": {
					Metadata: manifest.Metadata{Name: "app", Owner: "team"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "reg:unknown/postgres:15", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 1 {
			t.Fatalf("expected 1 error, got %d: %v", len(errs), errs)
		}
		if !strings.Contains(errs[0].Error(), `alias "unknown"`) {
			t.Errorf("error %q should contain alias name", errs[0].Error())
		}
	})

	t.Run("unknown alias in resource returns error", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{},
			Resources: map[string]*manifest.ResourceManifest{
				"db": {
					Metadata: manifest.Metadata{Name: "db", Owner: "team"},
					Spec:     manifest.ResourceSpec{ContainerSpec: manifest.ContainerSpec{Image: "reg:missing/postgres:15"}},
				},
			},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 1 {
			t.Fatalf("expected 1 error, got %d: %v", len(errs), errs)
		}
		if !strings.Contains(errs[0].Error(), `alias "missing"`) {
			t.Errorf("error %q should contain alias name", errs[0].Error())
		}
	})

	t.Run("empty alias after reg: returns error", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{
				"app": {
					Metadata: manifest.Metadata{Name: "app", Owner: "team"},
					Spec:     manifest.ApplicationSpec{ContainerSpec: manifest.ContainerSpec{Image: "reg:/postgres:15", Port: 80}},
				},
			},
			Resources: map[string]*manifest.ResourceManifest{},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 1 {
			t.Fatalf("expected 1 error, got %d: %v", len(errs), errs)
		}
		if !strings.Contains(errs[0].Error(), "alias name must not be empty") {
			t.Errorf("error %q should mention empty alias", errs[0].Error())
		}
	})

	t.Run("resource with no image is skipped", func(t *testing.T) {
		set := &ManifestSet{
			Applications: map[string]*manifest.ApplicationManifest{},
			Resources: map[string]*manifest.ResourceManifest{
				"db": {
					Metadata: manifest.Metadata{Name: "db", Owner: "team"},
					Spec:     manifest.ResourceSpec{},
				},
			},
		}
		errs := validateRegistryImages(set, registries)
		if len(errs) != 0 {
			t.Errorf("expected no errors for empty image, got: %v", errs)
		}
	})
}
