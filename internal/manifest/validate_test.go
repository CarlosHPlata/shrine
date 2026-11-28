package manifest

import (
	"strings"
	"testing"
)

func TestValidate_ValidApplication(t *testing.T) {
	m, err := Parse(testdataPath("hello-api.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	if err := Validate(m); err != nil {
		t.Errorf("expected no error, got: %v", err)
	}
}

func TestValidate_ValidResource(t *testing.T) {
	m, err := Parse(testdataPath("hello-db.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	if err := Validate(m); err != nil {
		t.Errorf("expected no error, got: %v", err)
	}
}

func TestValidate_ValidTeam(t *testing.T) {
	m, err := Parse(testdataPath("hello-team.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	if err := Validate(m); err != nil {
		t.Errorf("expected no error, got: %v", err)
	}
}

func TestValidate_InvalidApplication(t *testing.T) {
	m, err := Parse(testdataPath("invalid-app.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	err = Validate(m)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	msg := err.Error()
	expected := []string{
		"metadata.name is required",
		"metadata.owner is required",
		"spec.image is required",
		"spec.port must be greater than 0",
	}
	for _, e := range expected {
		if !strings.Contains(msg, e) {
			t.Errorf("error missing %q, got: %s", e, msg)
		}
	}
}

func TestValidate_InvalidResource(t *testing.T) {
	m, err := Parse(testdataPath("invalid-resource.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	err = Validate(m)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	msg := err.Error()
	expected := []string{
		"metadata.name is required",
		"metadata.owner is required",
		"spec.type is required",
	}
	for _, e := range expected {
		if !strings.Contains(msg, e) {
			t.Errorf("error missing %q, got: %s", e, msg)
		}
	}
}

func TestValidate_InvalidKind(t *testing.T) {
	m := &Manifest{
		TypeMeta: TypeMeta{
			Kind:       "Deployment",
			APIVersion: "shrine/v1",
		},
	}

	err := Validate(m)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	msg := err.Error()
	if !strings.Contains(msg, "kind must be one of: Team, Resource, Application") {
		t.Errorf("error missing kind validation, got: %s", msg)
	}
}

func TestValidate_ResourceEnvRules(t *testing.T) {
	cases := []struct {
		name    string
		env     []EnvVar
		wantErr string
	}{
		{
			name:    "reserved built-in name is rejected",
			env:     []EnvVar{{Name: "host", Value: "x"}},
			wantErr: "uses a reserved built-in name",
		},
		{
			name:    "missing source is rejected",
			env:     []EnvVar{{Name: "X"}},
			wantErr: "must set one of value/valueFrom/template/generated",
		},
		{
			name:    "multiple sources are rejected",
			env:     []EnvVar{{Name: "X", Value: "a", Generated: true}},
			wantErr: "value/valueFrom/template/generated are mutually exclusive",
		},
		{
			name:    "duplicate env name is rejected",
			env:     []EnvVar{{Name: "X", Value: "a"}, {Name: "X", Value: "b"}},
			wantErr: "duplicate name \"X\"",
		},
		{
			name:    "generated secret is valid",
			env:     []EnvVar{{Name: "PASSWORD", Generated: true}},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manifest{
				TypeMeta: TypeMeta{Kind: ResourceKind, APIVersion: "shrine/v1"},
				Resource: &ResourceManifest{
					Metadata: Metadata{Name: "r", Owner: "team-a"},
					Spec:     ResourceSpec{ContainerSpec: ContainerSpec{Env: tc.env}, Type: "postgres", Version: "16"},
				},
			}
			err := Validate(m)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidate_ResourceOutputRules(t *testing.T) {
	cases := []struct {
		name    string
		env     []EnvVar
		outputs []Output
		wantErr string
	}{
		{
			name:    "generated on output is rejected (migration)",
			outputs: []Output{{Name: "PW", Generated: true}},
			wantErr: "must not set value/valueFrom/generated",
		},
		{
			name:    "value on output is rejected (migration)",
			outputs: []Output{{Name: "DB", Value: "x"}},
			wantErr: "must not set value/valueFrom/generated",
		},
		{
			name:    "valueFrom on output is rejected (migration)",
			outputs: []Output{{Name: "PW", ValueFrom: "vault:proj/prod/PASS"}},
			wantErr: "must not set value/valueFrom/generated",
		},
		{
			name:    "non-template name matching no env or built-in is rejected",
			outputs: []Output{{Name: "mystery"}},
			wantErr: "has no template and matches no env var or built-in",
		},
		{
			name:    "duplicate output name is rejected",
			env:     []EnvVar{{Name: "DB", Value: "x"}},
			outputs: []Output{{Name: "DB"}, {Name: "DB"}},
			wantErr: "duplicate name \"DB\"",
		},
		{
			name:    "re-export of env var is valid",
			env:     []EnvVar{{Name: "DB", Value: "x"}},
			outputs: []Output{{Name: "DB"}},
			wantErr: "",
		},
		{
			name:    "host and port built-ins are valid",
			outputs: []Output{{Name: "host"}, {Name: "port"}},
			wantErr: "",
		},
		{
			name:    "template output is valid",
			env:     []EnvVar{{Name: "DB", Value: "x"}},
			outputs: []Output{{Name: "url", Template: "{{.host}}/{{.DB}}"}},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manifest{
				TypeMeta: TypeMeta{Kind: ResourceKind, APIVersion: "shrine/v1"},
				Resource: &ResourceManifest{
					Metadata: Metadata{Name: "r", Owner: "team-a"},
					Spec:     ResourceSpec{ContainerSpec: ContainerSpec{Env: tc.env}, Type: "postgres", Version: "16", Outputs: tc.outputs},
				},
			}
			err := Validate(m)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidate_ApplicationEnvRules(t *testing.T) {
	cases := []struct {
		name    string
		env     []EnvVar
		wantErr string
	}{
		{
			name:    "missing fields is rejected",
			env:     []EnvVar{{Name: "X"}},
			wantErr: "must set one of value/valueFrom/template",
		},
		{
			name:    "value and valueFrom is rejected",
			env:     []EnvVar{{Name: "X", Value: "a", ValueFrom: "resource.db.url"}},
			wantErr: "value/valueFrom/template are mutually exclusive",
		},
		{
			name:    "value and template is rejected",
			env:     []EnvVar{{Name: "X", Value: "a", Template: "{{.Y}}"}},
			wantErr: "value/valueFrom/template are mutually exclusive",
		},
		{
			name:    "valueFrom and template is rejected",
			env:     []EnvVar{{Name: "X", ValueFrom: "resource.db.url", Template: "{{.Y}}"}},
			wantErr: "value/valueFrom/template are mutually exclusive",
		},
		{
			name:    "template only is valid",
			env:     []EnvVar{{Name: "X", Template: "{{.Y}}"}},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manifest{
				TypeMeta: TypeMeta{Kind: ApplicationKind, APIVersion: "shrine/v1"},
				Application: &ApplicationManifest{
					Metadata: Metadata{Name: "a", Owner: "team-a"},
					Spec:     ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80, Env: tc.env}},
				},
			}
			err := Validate(m)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got: %v", err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
				}
			}
		})
	}
}

func TestValidate_RoutingAliasRules(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }

	validBase := func(routing Routing) *Manifest {
		return &Manifest{
			TypeMeta: TypeMeta{Kind: ApplicationKind, APIVersion: "shrine/v1"},
			Application: &ApplicationManifest{
				Metadata: Metadata{Name: "a", Owner: "team-a"},
				Spec:     ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80}, Routing: routing},
			},
		}
	}

	cases := []struct {
		name    string
		routing Routing
		wantErr string
	}{
		{
			name: "V1: aliases set but domain empty",
			routing: Routing{
				Domain:  "",
				Aliases: []RoutingAlias{{Host: "x.example.com"}},
			},
			wantErr: "aliases is set but spec.routing.domain is empty",
		},
		{
			name: "V2: alias with empty host",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: ""}},
			},
			wantErr: "aliases[0].host is required",
		},
		{
			name: "V3: alias host containing a space",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: "bad host"}},
			},
			wantErr: "contains invalid characters",
		},
		{
			name: "V4: alias pathPrefix missing leading slash",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: "x.example.com", PathPrefix: "finances"}},
			},
			wantErr: "must start with \"/\"",
		},
		{
			name: "V5: alias pathPrefix is exactly /",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: "x.example.com", PathPrefix: "/"}},
			},
			wantErr: "must not be just \"/\"",
		},
		{
			name: "V6: alias pathPrefix containing a tab",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: "x.example.com", PathPrefix: "/has\ttab"}},
			},
			wantErr: "contains invalid characters",
		},
		{
			name: "V7: alias vs primary same host+pathPrefix",
			routing: Routing{
				Domain:     "gateway.tail9a6ddb.ts.net",
				PathPrefix: "/finances",
				Aliases:    []RoutingAlias{{Host: "gateway.tail9a6ddb.ts.net", PathPrefix: "/finances"}},
			},
			wantErr: "duplicate route",
		},
		{
			name: "V7: alias vs alias duplicate",
			routing: Routing{
				Domain: "app.home.lab",
				Aliases: []RoutingAlias{
					{Host: "gateway.tail9a6ddb.ts.net", PathPrefix: "/finances"},
					{Host: "gateway.tail9a6ddb.ts.net", PathPrefix: "/finances"},
				},
			},
			wantErr: "alias[1]",
		},
		{
			name: "V7: trailing slash normalized collision",
			routing: Routing{
				Domain:     "app.home.lab",
				PathPrefix: "/x",
				Aliases:    []RoutingAlias{{Host: "app.home.lab", PathPrefix: "/x/"}},
			},
			wantErr: "duplicate route",
		},
		{
			name: "valid alias with explicit stripPrefix false",
			routing: Routing{
				Domain:  "app.home.lab",
				Aliases: []RoutingAlias{{Host: "gw.example.com", PathPrefix: "/api", StripPrefix: boolPtr(false)}},
			},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validBase(tc.routing)
			err := Validate(m)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidateRoutingAliases_TLS_DoesNotAffectCollisionKey(t *testing.T) {
	validBase := func(routing Routing) *Manifest {
		return &Manifest{
			TypeMeta: TypeMeta{Kind: ApplicationKind, APIVersion: "shrine/v1"},
			Application: &ApplicationManifest{
				Metadata: Metadata{Name: "a", Owner: "team-a"},
				Spec:     ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80}, Routing: routing},
			},
		}
	}

	cases := []struct {
		name    string
		routing Routing
		wantErr string
	}{
		{
			// FR-006: tls flag is not a uniqueness key; same host+pathPrefix with
			// different tls values is still a duplicate collision.
			name: "same host+pathPrefix different tls is still a duplicate",
			routing: Routing{
				Domain: "app.home.lab",
				Aliases: []RoutingAlias{
					{Host: "x.example.com", PathPrefix: "/api", TLS: false},
					{Host: "x.example.com", PathPrefix: "/api", TLS: true},
				},
			},
			wantErr: "alias[1]",
		},
		{
			// Different hosts with both tls:true must not collide.
			name: "different hosts both tls true is valid",
			routing: Routing{
				Domain: "app.home.lab",
				Aliases: []RoutingAlias{
					{Host: "a.example.com", TLS: true},
					{Host: "b.example.com", TLS: true},
				},
			},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validBase(tc.routing)
			err := Validate(m)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidate_InvalidTeam(t *testing.T) {
	m, err := Parse(testdataPath("invalid-team.yml"))
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	err = Validate(m)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	msg := err.Error()
	expected := []string{
		"metadata.name is required",
		"spec.displayName is required",
		"spec.contact is required",
	}
	for _, e := range expected {
		if !strings.Contains(msg, e) {
			t.Errorf("error missing %q, got: %s", e, msg)
		}
	}
}

func TestValidate_VolumeMountRules(t *testing.T) {
	cases := []struct {
		name    string
		mounts  []VolumeMount
		wantErr string
	}{
		{
			name:    "missing name is rejected",
			mounts:  []VolumeMount{{MountPath: "/data"}},
			wantErr: "spec.volumes[0].name is required",
		},
		{
			name:    "missing mountPath is rejected",
			mounts:  []VolumeMount{{Name: "data"}},
			wantErr: "spec.volumes[0].mountPath is required",
		},
		{
			name:    "non-absolute mountPath is rejected",
			mounts:  []VolumeMount{{Name: "data", MountPath: "relative/path"}},
			wantErr: "must be absolute (starts with /)",
		},
		{
			name:    "duplicate name is rejected",
			mounts:  []VolumeMount{{Name: "data", MountPath: "/a"}, {Name: "data", MountPath: "/b"}},
			wantErr: "spec.volumes has duplicate name \"data\"",
		},
		{
			name:    "duplicate mountPath is rejected",
			mounts:  []VolumeMount{{Name: "a", MountPath: "/data"}, {Name: "b", MountPath: "/data"}},
			wantErr: "spec.volumes has duplicate mountPath \"/data\"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manifest{
				TypeMeta: TypeMeta{Kind: ApplicationKind, APIVersion: "shrine/v1"},
				Application: &ApplicationManifest{
					Metadata: Metadata{Name: "a", Owner: "team-a"},
					Spec:     ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80, Volumes: tc.mounts}},
				},
			}
			err := Validate(m)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidate_EmptyCommandListIsRejected(t *testing.T) {
	cases := map[string]*Manifest{
		"Application": applicationManifest(ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80, Command: []string{}}}),
		"Resource":    resourceManifest(ResourceSpec{ContainerSpec: ContainerSpec{Command: []string{}}, Type: "postgres"}),
	}
	for kind, m := range cases {
		t.Run(kind, func(t *testing.T) {
			err := Validate(m)
			want := "spec.command must not be empty"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("expected error containing %q, got: %v", want, err)
			}
		})
	}
}

func TestValidate_EmptyCommandItemIsRejected(t *testing.T) {
	cases := map[string]*Manifest{
		"Application": applicationManifest(ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80, Command: []string{"npm", ""}}}),
		"Resource":    resourceManifest(ResourceSpec{ContainerSpec: ContainerSpec{Command: []string{"npm", ""}}, Type: "postgres"}),
	}
	for kind, m := range cases {
		t.Run(kind, func(t *testing.T) {
			err := Validate(m)
			want := "spec.command[1] must not be empty"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("expected error containing %q, got: %v", want, err)
			}
		})
	}
}

func TestValidate_DockerSocketRules(t *testing.T) {
	const want = `spec.dockerSocket must be "readOnly"`
	for _, tc := range []struct {
		name, value string
		wantErr     bool
	}{
		{"readOnly is accepted", "readOnly", false},
		{"empty is accepted", "", false},
		{"readWrite is rejected", "readWrite", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cases := map[string]*Manifest{
				"Application": applicationManifest(ApplicationSpec{ContainerSpec: ContainerSpec{Image: "img", Port: 80, DockerSocket: tc.value}}),
				"Resource":    resourceManifest(ResourceSpec{ContainerSpec: ContainerSpec{DockerSocket: tc.value}, Type: "postgres"}),
			}
			for kind, m := range cases {
				err := Validate(m)
				if !tc.wantErr {
					if err != nil {
						t.Errorf("%s: expected no error, got: %v", kind, err)
					}
					continue
				}
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s: expected error containing %q, got: %v", kind, want, err)
				}
			}
		})
	}
}

func resourceManifest(spec ResourceSpec) *Manifest {
	return &Manifest{
		TypeMeta: TypeMeta{Kind: ResourceKind, APIVersion: "shrine/v1"},
		Resource: &ResourceManifest{Metadata: Metadata{Name: "db", Owner: "team-a"}, Spec: spec},
	}
}

func applicationManifest(spec ApplicationSpec) *Manifest {
	return &Manifest{
		TypeMeta:    TypeMeta{Kind: ApplicationKind, APIVersion: "shrine/v1"},
		Application: &ApplicationManifest{Metadata: Metadata{Name: "web", Owner: "team-a"}, Spec: spec},
	}
}

// The version-required rule moved to the planner, where the effective policy
// is known (spec 033, design TD-7).
func TestValidate_ResourceWithoutVersionPassesParseTimeValidation(t *testing.T) {
	if err := Validate(resourceManifest(ResourceSpec{Type: "postgres"})); err != nil {
		t.Errorf("expected no error for a resource without version, got: %v", err)
	}
}

func TestValidate_ImagePullPolicyEnum(t *testing.T) {
	const want = "spec.imagePullPolicy must be one of Always, IfNotPresent, Pinned"

	for _, policy := range []string{"", "Always", "IfNotPresent", "Pinned"} {
		if err := Validate(applicationManifest(ApplicationSpec{ContainerSpec: ContainerSpec{Image: "web", Port: 80, ImagePullPolicy: policy}})); err != nil {
			t.Errorf("application policy %q must be accepted, got: %v", policy, err)
		}
		if err := Validate(resourceManifest(ResourceSpec{ContainerSpec: ContainerSpec{ImagePullPolicy: policy}, Type: "postgres"})); err != nil {
			t.Errorf("resource policy %q must be accepted, got: %v", policy, err)
		}
	}

	err := Validate(applicationManifest(ApplicationSpec{ContainerSpec: ContainerSpec{Image: "web", Port: 80, ImagePullPolicy: "Sometimes"}}))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("application with an unknown policy: got %v, want %q", err, want)
	}
	err = Validate(resourceManifest(ResourceSpec{ContainerSpec: ContainerSpec{ImagePullPolicy: "Sometimes"}, Type: "postgres"}))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("resource with an unknown policy: got %v, want %q", err, want)
	}
}
