package dockercontainer

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/CarlosHPlata/shrine/internal/config"
	"github.com/CarlosHPlata/shrine/internal/engine"
	"github.com/CarlosHPlata/shrine/internal/state"
	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// fakeDockerAPI drives CreateContainer down the fresh-create path and stops it
// at the point of creation: ImageList resolves the digest without a pull,
// ContainerInspect reports no existing container, and ContainerCreate captures
// the container spec then fails — so the flow never reaches recordDeployment
// and the test needs no state store and touches no filesystem.
type fakeDockerAPI struct {
	createdConfig  *container.Config
	createdHost    *container.HostConfig
	createErr      error
	imageListCalls int
}

func (f *fakeDockerAPI) ContainerCreate(_ context.Context, cfg *container.Config, host *container.HostConfig, _ *network.NetworkingConfig, _ *ocispec.Platform, _ string) (container.CreateResponse, error) {
	f.createdConfig = cfg
	f.createdHost = host
	return container.CreateResponse{}, f.createErr
}

func (f *fakeDockerAPI) ContainerInspect(context.Context, string) (container.InspectResponse, error) {
	return container.InspectResponse{}, errdefs.ErrNotFound
}

func (f *fakeDockerAPI) ImageList(context.Context, image.ListOptions) ([]image.Summary, error) {
	f.imageListCalls++
	return []image.Summary{{ID: "sha256:test-digest"}}, nil
}

func (f *fakeDockerAPI) ContainerRemove(context.Context, string, container.RemoveOptions) error {
	panic("unexpected ContainerRemove")
}

func (f *fakeDockerAPI) ContainerStart(context.Context, string, container.StartOptions) error {
	panic("unexpected ContainerStart")
}

func (f *fakeDockerAPI) ImageInspect(context.Context, string, ...client.ImageInspectOption) (image.InspectResponse, error) {
	panic("unexpected ImageInspect")
}

func (f *fakeDockerAPI) ImagePull(context.Context, string, image.PullOptions) (io.ReadCloser, error) {
	panic("unexpected ImagePull")
}

func (f *fakeDockerAPI) NetworkCreate(context.Context, string, network.CreateOptions) (network.CreateResponse, error) {
	panic("unexpected NetworkCreate")
}

func (f *fakeDockerAPI) NetworkInspect(context.Context, string, network.InspectOptions) (network.Inspect, error) {
	panic("unexpected NetworkInspect")
}

func (f *fakeDockerAPI) NetworkRemove(context.Context, string) error {
	panic("unexpected NetworkRemove")
}

func (f *fakeDockerAPI) VolumeCreate(context.Context, volume.CreateOptions) (volume.Volume, error) {
	panic("unexpected VolumeCreate")
}

func (f *fakeDockerAPI) VolumeInspect(context.Context, string) (volume.Volume, error) {
	panic("unexpected VolumeInspect")
}

type recordingObserver struct {
	events []engine.Event
}

func (r *recordingObserver) OnEvent(e engine.Event) {
	r.events = append(r.events, e)
}

func (r *recordingObserver) find(name string, status engine.EventStatus) (engine.Event, bool) {
	for _, e := range r.events {
		if e.Name == name && e.Status == status {
			return e, true
		}
	}
	return engine.Event{}, false
}

var testRegistries = []config.RegistryConfig{{Host: "docker.io", Alias: "myregistry"}}

func aliasTestOp(imageRef string) engine.CreateContainerOp {
	return engine.CreateContainerOp{
		Team:            "shrine-deploy-test",
		Name:            "alias-app",
		Kind:            "Application",
		Image:           imageRef,
		ImagePullPolicy: "IfNotPresent",
	}
}

// captureCreatedImage runs a fresh creation for imageRef and returns the image
// reference that reached ContainerCreate — the operator-observable outcome the
// spec's VR-002 demands tests assert on.
func captureCreatedImage(t *testing.T, imageRef string) string {
	t.Helper()
	fake := &fakeDockerAPI{createErr: errors.New("create rejected by fake")}
	backend := &DockerBackend{
		client:     fake,
		registries: testRegistries,
		observer:   engine.NoopObserver{},
	}

	if err := backend.CreateContainer(aliasTestOp(imageRef)); err == nil {
		t.Fatal("expected CreateContainer to surface the fake's creation error")
	}
	if fake.createdConfig == nil {
		t.Fatal("ContainerCreate was never called")
	}
	return fake.createdConfig.Image
}

func TestCreateContainer_ExpandsAliasIntoContainerSpec(t *testing.T) {
	got := captureCreatedImage(t, "reg:myregistry/traefik/whoami:latest")

	if want := "docker.io/traefik/whoami:latest"; got != want {
		t.Errorf("container spec image = %q, want %q", got, want)
	}
	if strings.HasPrefix(got, "reg:") {
		t.Errorf("container spec image %q still carries the reg: alias prefix", got)
	}
}

func TestCreateContainer_BareAliasExpandsToHost(t *testing.T) {
	got := captureCreatedImage(t, "reg:myregistry")

	if want := "docker.io"; got != want {
		t.Errorf("container spec image = %q, want %q", got, want)
	}
}

func TestCreateContainer_PlainReferencePassesThroughUnchanged(t *testing.T) {
	got := captureCreatedImage(t, "nginx:latest")

	if want := "nginx:latest"; got != want {
		t.Errorf("container spec image = %q, want %q", got, want)
	}
}

// A pre-resolved op must reach ContainerCreate without a second resolution:
// the fake's ImagePull and ImageInspect panic, and ImageList is counted. The
// container is created from ResolvedRef while Image keeps the written form.
func TestCreateContainer_SkipsResolutionWhenImageIDIsSet(t *testing.T) {
	fake := &fakeDockerAPI{createErr: errors.New("create rejected by fake")}
	backend := &DockerBackend{
		client:     fake,
		registries: testRegistries,
		observer:   engine.NoopObserver{},
	}
	op := aliasTestOp("reg:myregistry/traefik/whoami:latest")
	op.ResolvedRef = "docker.io/traefik/whoami:latest"
	op.ImageID = "sha256:resolved-by-the-pre-pass"

	if err := backend.CreateContainer(op); err == nil {
		t.Fatal("expected CreateContainer to surface the fake's creation error")
	}

	if fake.imageListCalls != 0 {
		t.Errorf("ImageList called %d times; a pre-resolved op must not resolve again", fake.imageListCalls)
	}
	if fake.createdConfig == nil {
		t.Fatal("ContainerCreate was never called")
	}
	if got, want := fake.createdConfig.Image, "docker.io/traefik/whoami:latest"; got != want {
		t.Errorf("container spec image = %q, want the pre-resolved reference %q", got, want)
	}
}

// TD-2: the hash keys on the local image id, never on the registry digest, so
// an upgrade to the pre-pass recreates nothing.
func TestConfigHash_KeysOnTheLocalImageID(t *testing.T) {
	op := engine.CreateContainerOp{
		Team:             "team-a",
		Name:             "web",
		Image:            "docker.io/traefik/whoami:latest",
		ImageID:          "sha256:local",
		Env:              []string{"A=1"},
		Volumes:          []engine.VolumeMount{{Name: "data", MountPath: "/data"}},
		PortBindings:     []engine.PortBinding{{HostIP: "127.0.0.1", HostPort: "30000", ContainerPort: "80", Protocol: "tcp"}},
		ExposeToPlatform: true,
	}

	want := state.ConfigHash("sha256:local", []string{"A=1"}, []string{"data:/data"}, []string{"127.0.0.1:30000:80/tcp"}, true)
	if got := configHash(op, op.ImageID); got != want {
		t.Errorf("configHash = %q, want the pre-feature hash %q", got, want)
	}
	if configHash(op, "sha256:other") == want {
		t.Error("a different local image id must change the hash")
	}
}

func TestCreateContainer_CreateFailureNamesImage(t *testing.T) {
	fake := &fakeDockerAPI{createErr: errors.New("invalid reference format")}
	obs := &recordingObserver{}
	backend := &DockerBackend{
		client:     fake,
		registries: testRegistries,
		observer:   obs,
	}

	if err := backend.CreateContainer(aliasTestOp("reg:myregistry/traefik/whoami:latest")); err == nil {
		t.Fatal("expected CreateContainer to surface the creation error")
	}

	event, ok := obs.find("container.create", engine.StatusError)
	if !ok {
		t.Fatal("no container.create error event was emitted")
	}
	if got, want := event.Fields["image"], "docker.io/traefik/whoami:latest"; got != want {
		t.Errorf("error event image field = %q, want %q", got, want)
	}
	if got, want := event.Fields["name"], "shrine-deploy-test.alias-app"; got != want {
		t.Errorf("error event name field = %q, want %q", got, want)
	}
	want := `creating container "shrine-deploy-test.alias-app" (image "docker.io/traefik/whoami:latest"): invalid reference format`
	if got := event.Fields["error"]; got != want {
		t.Errorf("error event text:\ngot  %q\nwant %q", got, want)
	}
}

func TestConfigHash_CommandChangesTheHash(t *testing.T) {
	without := engine.CreateContainerOp{Team: "team-a", Name: "web", Image: "node:22", Env: []string{"A=1"}}

	withStart := without
	withStart.Command = []string{"npm", "start"}

	withWorker := without
	withWorker.Command = []string{"npm", "run", "worker"}

	if configHash(without, "sha256:local") == configHash(withStart, "sha256:local") {
		t.Error("adding a command must change the config hash")
	}
	if configHash(withStart, "sha256:local") == configHash(withWorker, "sha256:local") {
		t.Error("changing the command must change the config hash")
	}
	if configHash(withStart, "sha256:local") != configHash(withStart, "sha256:local") {
		t.Error("an unchanged command must keep the config hash")
	}
}

// A workload without command must keep the hash recorded before the field
// existed, so upgrading Shrine recreates nothing. The literal was computed with
// the pre-040 ConfigHash (git HEAD fc405cb), not with the current code.
func TestConfigHash_NoCommandKeepsThePreUpgradeHash(t *testing.T) {
	op := engine.CreateContainerOp{
		Team:             "team-a",
		Name:             "web",
		Image:            "docker.io/traefik/whoami:latest",
		ImageID:          "sha256:local",
		Env:              []string{"A=1"},
		Volumes:          []engine.VolumeMount{{Name: "data", MountPath: "/data"}},
		PortBindings:     []engine.PortBinding{{HostIP: "127.0.0.1", HostPort: "30000", ContainerPort: "80", Protocol: "tcp"}},
		ExposeToPlatform: true,
	}

	const preUpgrade = "1c2978390d17d3d33980163dab710d7e652dde66532e7b5643e474c51e59533f"
	if got := configHash(op, op.ImageID); got != preUpgrade {
		t.Errorf("configHash = %q, want the pre-upgrade hash %q", got, preUpgrade)
	}
}

func TestConfigHash_DockerSocketChangesTheHash(t *testing.T) {
	without := engine.CreateContainerOp{Team: "team-a", Name: "web", Image: "node:22", Env: []string{"A=1"}}
	with := without
	with.DockerSocket = true

	if configHash(without, "sha256:local") == configHash(with, "sha256:local") {
		t.Error("adding the docker socket must change the config hash")
	}
}

func TestConfigHash_NoDockerSocketKeepsThePreUpgradeHash(t *testing.T) {
	op := engine.CreateContainerOp{
		Env:              []string{"A=1"},
		Volumes:          []engine.VolumeMount{{Name: "data", MountPath: "/data"}},
		ExposeToPlatform: true,
	}

	want := state.ConfigHash("sha256:local", op.Env, []string{"data:/data"}, []string{}, true)
	if got := configHash(op, "sha256:local"); got != want {
		t.Errorf("configHash = %q, want the pre-upgrade hash %q", got, want)
	}
}

// captureCreatedConfig runs a fresh creation for op and returns the container
// config that reached ContainerCreate.
func captureCreatedConfig(t *testing.T, op engine.CreateContainerOp) *container.Config {
	t.Helper()
	fake := &fakeDockerAPI{createErr: errors.New("create rejected by fake")}
	backend := &DockerBackend{client: fake, registries: testRegistries, observer: engine.NoopObserver{}}

	if err := backend.CreateContainer(op); err == nil {
		t.Fatal("expected CreateContainer to surface the fake's creation error")
	}
	if fake.createdConfig == nil {
		t.Fatal("ContainerCreate was never called")
	}
	return fake.createdConfig
}

func TestCreateContainer_CommandBecomesCmdAndKeepsTheEntrypoint(t *testing.T) {
	op := aliasTestOp("node:22")
	op.Command = []string{"npm", "run", "worker"}

	cfg := captureCreatedConfig(t, op)

	if want := []string{"npm", "run", "worker"}; !reflect.DeepEqual([]string(cfg.Cmd), want) {
		t.Errorf("container Cmd = %q, want %q", cfg.Cmd, want)
	}
	if cfg.Entrypoint != nil {
		t.Errorf("container Entrypoint = %q, want unset so the image's entrypoint is kept", cfg.Entrypoint)
	}
}

func TestCreateContainer_NoCommandLeavesCmdUnset(t *testing.T) {
	cfg := captureCreatedConfig(t, aliasTestOp("node:22"))

	if cfg.Cmd != nil {
		t.Errorf("container Cmd = %q, want unset so the image's default command runs", cfg.Cmd)
	}
}

func captureCreatedMounts(t *testing.T, op engine.CreateContainerOp) []mount.Mount {
	t.Helper()
	fake := &fakeDockerAPI{createErr: errors.New("create rejected by fake")}
	backend := &DockerBackend{client: fake, registries: testRegistries, observer: engine.NoopObserver{}}

	if err := backend.CreateContainer(op); err == nil {
		t.Fatal("expected CreateContainer to surface the fake's creation error")
	}
	if fake.createdHost == nil {
		t.Fatal("ContainerCreate was never called")
	}
	return fake.createdHost.Mounts
}

func TestCreateContainer_DockerSocketIsBoundReadOnly(t *testing.T) {
	op := aliasTestOp("node:22")
	op.DockerSocket = true

	want := mount.Mount{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock", ReadOnly: true}
	if got := captureCreatedMounts(t, op); !slices.Contains(got, want) {
		t.Errorf("mounts = %+v, want to include %+v", got, want)
	}
}

func TestCreateContainer_NoDockerSocketMountsNothing(t *testing.T) {
	for _, m := range captureCreatedMounts(t, aliasTestOp("node:22")) {
		if m.Target == "/var/run/docker.sock" {
			t.Errorf("unexpected docker socket mount %+v", m)
		}
	}
}
