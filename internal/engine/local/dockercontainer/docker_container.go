package dockercontainer

import (
	"context"
	"fmt"
	"strconv"

	"github.com/CarlosHPlata/shrine/internal/engine"
	"github.com/CarlosHPlata/shrine/internal/state"
	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

func (backend *DockerBackend) CreateContainer(op engine.CreateContainerOp) error {
	ctx := context.Background()
	cName := containerName(op.Team, op.Name)
	netName := networkName(op.Team)
	record := newDeploymentRecord(op)

	resolvedRef, imageID, err := backend.resolveContainerImage(ctx, op)
	if err != nil {
		return err
	}
	op.ResolvedRef = resolvedRef

	if err := backend.resolvePublishBinding(&op); err != nil {
		return err
	}

	record.ConfigHash = configHash(op, imageID)

	existing, err := backend.client.ContainerInspect(ctx, cName)
	switch {
	case err == nil:
		deployments, stateErr := backend.state.Deployments.List(op.Team)
		if stateErr != nil {
			return backend.emitErr("deployment.list", map[string]string{"team": op.Team},
				fmt.Errorf("listing deployments for team %q: %w", op.Team, stateErr))
		}

		if isContainerUpToDate(deployments, op.Name, record.ConfigHash) {
			return backend.ensureRunning(ctx, cName, existing, op, record)
		}

		if err := backend.removeStaleContainer(ctx, cName, existing.ID); err != nil {
			return err
		}

	case !errdefs.IsNotFound(err):
		return backend.emitErr("container.inspect", map[string]string{"name": cName},
			fmt.Errorf("inspecting container %q: %w", cName, err))
	}

	return backend.createFreshContainer(ctx, op, cName, netName, record)
}

// newDeploymentRecord is built before the registry alias is expanded because
// get and describe show the reference as the manifest wrote it.
func newDeploymentRecord(op engine.CreateContainerOp) state.Deployment {
	return state.Deployment{
		Kind:   op.Kind,
		Name:   op.Name,
		Image:  op.Image,
		Policy: op.ImagePullPolicy,
	}
}

// resolveContainerImage returns the reference the container is created from
// and the image id the config hash keys on; op.Image is never rewritten. A
// direct caller such as the Traefik plugin carries no pre-pass result, so the
// alias is expanded here, once, before anything reads the reference (#33).
func (backend *DockerBackend) resolveContainerImage(ctx context.Context, op engine.CreateContainerOp) (string, string, error) {
	if op.ImageID != "" {
		return op.ResolvedRef, op.ImageID, nil
	}

	expanded, err := expandRegistryAlias(op.Image, backend.registries)
	if err != nil {
		return "", "", backend.emitErr("registry.alias", map[string]string{"ref": op.Image}, err)
	}

	located, err := backend.locateImage(ctx, expanded, op.ImagePullPolicy)
	if err != nil {
		return "", "", err
	}
	return expanded, located.ID, nil
}

func (backend *DockerBackend) ensureRunning(ctx context.Context, cName string, existing container.InspectResponse, op engine.CreateContainerOp, record state.Deployment) error {
	if !existing.State.Running {
		backend.emitInfo("container.start", map[string]string{"name": cName})
		if err := backend.client.ContainerStart(ctx, existing.ID, container.StartOptions{}); err != nil {
			return backend.emitErr("container.start", map[string]string{"name": cName},
				fmt.Errorf("starting container %q: %w", cName, err))
		}
	}
	backend.emitPublished(op)
	return backend.recordDeployment(op.Team, record, existing.ID)
}

func (backend *DockerBackend) removeStaleContainer(ctx context.Context, cName, existingID string) error {
	backend.emitInfo("container.recreate", map[string]string{"name": cName})
	if err := backend.client.ContainerRemove(ctx, existingID, container.RemoveOptions{Force: true}); err != nil {
		return backend.emitErr("container.remove", map[string]string{"name": cName},
			fmt.Errorf("removing stale container %q: %w", cName, err))
	}
	return nil
}

func (backend *DockerBackend) createFreshContainer(ctx context.Context, op engine.CreateContainerOp, cName, netName string, record state.Deployment) error {
	backend.emitInfo("container.fresh", map[string]string{"name": cName})

	labels := map[string]string{
		"shrine.team":     op.Team,
		"shrine.resource": op.Name,
		"shrine.kind":     op.Kind,
	}

	mounts, err := backend.buildMounts(ctx, op)
	if err != nil {
		return err
	}

	exposedPorts, portBindings := buildPortBindings(op.PortBindings)

	created, err := backend.client.ContainerCreate(ctx,
		&container.Config{
			Image:        op.ResolvedRef,
			Cmd:          op.Command,
			Env:          op.Env,
			Labels:       labels,
			ExposedPorts: exposedPorts,
		},
		&container.HostConfig{
			Mounts:        mounts,
			PortBindings:  portBindings,
			RestartPolicy: buildRestartPolicy(op.RestartPolicy),
		},
		buildNetwork(op, netName),
		nil,
		cName,
	)
	if err != nil {
		return backend.emitErr("container.create", map[string]string{"name": cName, "image": op.ResolvedRef},
			fmt.Errorf("creating container %q (image %q): %w", cName, op.ResolvedRef, err))
	}

	if err := backend.client.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		return backend.emitErr("container.start", map[string]string{"name": cName},
			fmt.Errorf("starting container %q: %w", cName, err))
	}

	backend.emitFinished("container.created", map[string]string{"name": cName})
	backend.emitPublished(op)
	return backend.recordDeployment(op.Team, record, created.ID)
}

// emitPublished announces the resolved host-port mapping after the container
// is up — the deploy output is where an operator discovers an automatically
// assigned port.
func (backend *DockerBackend) emitPublished(op engine.CreateContainerOp) {
	if op.Publish == nil {
		return
	}
	for _, b := range op.PortBindings {
		if b.HostIP != loopbackHostIP {
			continue
		}
		backend.emitFinished("hostport.published", map[string]string{
			"team":          op.Team,
			"name":          op.Name,
			"hostPort":      b.HostPort,
			"containerPort": b.ContainerPort,
			"proto":         resolvedProto(b),
		})
		return
	}
}

func (backend *DockerBackend) buildMounts(ctx context.Context, op engine.CreateContainerOp) ([]mount.Mount, error) {
	mounts := make([]mount.Mount, 0, len(op.Volumes)+len(op.BindMounts))
	for _, v := range op.Volumes {
		if err := backend.ensureVolume(ctx, op, v); err != nil {
			return nil, err
		}
		mounts = append(mounts, mount.Mount{
			Type:   mount.TypeVolume,
			Source: volumeName(op.Team, op.Name, v.Name),
			Target: v.MountPath,
		})
	}
	for _, b := range op.BindMounts {
		mounts = append(mounts, mount.Mount{
			Type:   mount.TypeBind,
			Source: b.Source,
			Target: b.Target,
		})
	}
	if op.DockerSocket {
		mounts = append(mounts, mount.Mount{
			Type:     mount.TypeBind,
			Source:   engine.DockerSocketPath,
			Target:   engine.DockerSocketPath,
			ReadOnly: true,
		})
	}
	return mounts, nil
}

func buildRestartPolicy(name string) container.RestartPolicy {
	if name == "" {
		return container.RestartPolicy{}
	}
	return container.RestartPolicy{Name: container.RestartPolicyMode(name)}
}

const loopbackHostIP = "127.0.0.1"

// resolvePublishBinding turns the publish request on op into a concrete
// loopback port binding: an explicit port is claimed in the store, an
// automatic one is looked up or allocated (idempotent, so redeploys keep
// their port).
func (backend *DockerBackend) resolvePublishBinding(op *engine.CreateContainerOp) error {
	if op.Publish == nil {
		return nil
	}

	hostPort := op.Publish.HostPort
	var err error
	if hostPort > 0 {
		err = backend.state.HostPorts.ClaimHostPort(op.Team, op.Name, hostPort)
	} else {
		hostPort, err = backend.state.HostPorts.AllocateHostPort(op.Team, op.Name)
	}
	if err != nil {
		return backend.emitErr("hostport.resolve", map[string]string{"team": op.Team, "name": op.Name},
			fmt.Errorf("resolving published host port for %q: %w", containerName(op.Team, op.Name), err))
	}

	op.PortBindings = append(op.PortBindings, engine.PortBinding{
		HostIP:        loopbackHostIP,
		HostPort:      strconv.Itoa(hostPort),
		ContainerPort: strconv.Itoa(op.Publish.ContainerPort),
		Protocol:      "tcp",
	})
	return nil
}

func buildPortBindings(bindings []PortBinding) (nat.PortSet, nat.PortMap) {
	if len(bindings) == 0 {
		return nil, nil
	}
	exposed := nat.PortSet{}
	pmap := nat.PortMap{}
	for _, b := range bindings {
		key := nat.Port(b.ContainerPort + "/" + resolvedProto(b))
		exposed[key] = struct{}{}
		pmap[key] = append(pmap[key], nat.PortBinding{HostIP: b.HostIP, HostPort: b.HostPort})
	}
	return exposed, pmap
}

func resolvedProto(b PortBinding) string {
	if b.Protocol == "" {
		return "tcp"
	}
	return b.Protocol
}

// PortBinding mirrors engine.PortBinding to keep the local helper signature
// independent of the engine import path inside this file.
type PortBinding = engine.PortBinding

func buildNetwork(op engine.CreateContainerOp, netName string) *network.NetworkingConfig {
	if op.Team == platformTeam {
		return &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			platformNetworkName: {},
		}}
	}
	endpoints := map[string]*network.EndpointSettings{
		netName: {},
	}
	if op.ExposeToPlatform {
		endpoints[platformNetworkName] = &network.EndpointSettings{}
	}
	return &network.NetworkingConfig{EndpointsConfig: endpoints}
}

func isContainerUpToDate(deployments []state.Deployment, name, wantHash string) bool {
	for _, d := range deployments {
		if d.Name == name {
			return d.ConfigHash == wantHash
		}
	}
	return false
}

func (backend *DockerBackend) RemoveContainer(op engine.RemoveContainerOp) error {
	ctx := context.Background()
	cName := containerName(op.Team, op.Name)

	existing, err := backend.client.ContainerInspect(ctx, cName)
	if err != nil && !errdefs.IsNotFound(err) {
		return backend.emitErr("container.inspect", map[string]string{"name": cName},
			fmt.Errorf("inspecting container %q: %w", cName, err))
	}

	if errdefs.IsNotFound(err) {
		backend.emitInfo("container.remove", map[string]string{"name": cName, "reason": "not found"})
	} else {
		backend.emitStarted("container.remove", map[string]string{"name": cName})
		if err = backend.client.ContainerRemove(
			ctx,
			existing.ID,
			container.RemoveOptions{Force: true},
		); err != nil {
			return backend.emitErr("container.remove", map[string]string{"name": cName},
				fmt.Errorf("removing container %q: %w", cName, err))
		}
	}

	if err := backend.removeDeployment(op); err != nil {
		return backend.emitErr("deployment.remove", map[string]string{"name": cName},
			fmt.Errorf("removing deployment for %q: %w", cName, err))
	}

	backend.emitFinished("container.remove", map[string]string{"name": cName})
	return nil
}

func (backend *DockerBackend) recordDeployment(team string, record state.Deployment, containerID string) error {
	record.ContainerID = containerID
	return backend.state.Deployments.Record(team, record)
}

func configHash(op engine.CreateContainerOp, digest string) string {
	volSpecs := make([]string, len(op.Volumes))
	for i, v := range op.Volumes {
		volSpecs[i] = v.Name + ":" + v.MountPath
	}
	// The socket joins the spec only when set so hashes recorded before the
	// field existed survive the upgrade without forced recreates.
	if op.DockerSocket {
		volSpecs = append(volSpecs, "docker.sock:"+engine.DockerSocketPath+":ro")
	}
	portSpecs := make([]string, len(op.PortBindings))
	for i, b := range op.PortBindings {
		// HostIP joins the spec only when set so pre-existing hashes (all
		// wildcard binds) survive the upgrade without forced recreates.
		spec := fmt.Sprintf("%s:%s/%s", b.HostPort, b.ContainerPort, resolvedProto(b))
		if b.HostIP != "" {
			spec = b.HostIP + ":" + spec
		}
		portSpecs[i] = spec
	}
	return state.ConfigHash(digest, op.Env, volSpecs, portSpecs, op.ExposeToPlatform, op.Command...)
}

func (backend *DockerBackend) removeDeployment(op engine.RemoveContainerOp) error {
	return backend.state.Deployments.Remove(op.Team, op.Name)
}

func containerName(team string, name string) string {
	return fmt.Sprintf("%s.%s", team, name)
}
