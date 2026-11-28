//go:build integration

package testutils

import (
	"context"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

func (tc *TestCase) AssertContainerRunning(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", name, err)
		return tc
	}
	if info.State.Status != "running" {
		tc.t.Errorf("container %q status = %q, want \"running\"", name, info.State.Status)
	}
	return tc
}

func (tc *TestCase) AssertContainerNotExists(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	_, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err == nil {
		tc.t.Errorf("expected container %q to NOT exist", name)
	}
	return tc
}

func (tc *TestCase) AssertContainerHasBindMount(containerName, hostSource, target string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	for _, m := range info.Mounts {
		if m.Type == "bind" && m.Source == hostSource && m.Destination == target {
			return tc
		}
	}
	tc.t.Errorf("container %q missing bind mount %s → %s\nmounts: %+v", containerName, hostSource, target, info.Mounts)
	return tc
}

// AssertContainerHasReadOnlyBindMount asserts the bind mount exists and is read-only.
func (tc *TestCase) AssertContainerHasReadOnlyBindMount(containerName, hostSource, target string) *TestCase {
	tc.t.Helper()
	info, err := tc.DockerClient.ContainerInspect(context.Background(), containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	for _, m := range info.Mounts {
		if m.Type == "bind" && m.Source == hostSource && m.Destination == target {
			if m.RW {
				tc.t.Errorf("container %q bind mount %s → %s is read-write, want read-only", containerName, hostSource, target)
			}
			return tc
		}
	}
	tc.t.Errorf("container %q missing bind mount %s → %s\nmounts: %+v", containerName, hostSource, target, info.Mounts)
	return tc
}

// AssertContainerHasNoBindMount asserts no bind mount targets the given path.
func (tc *TestCase) AssertContainerHasNoBindMount(containerName, target string) *TestCase {
	tc.t.Helper()
	info, err := tc.DockerClient.ContainerInspect(context.Background(), containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	for _, m := range info.Mounts {
		if m.Destination == target {
			tc.t.Errorf("container %q unexpectedly mounts %s: %+v", containerName, target, m)
		}
	}
	return tc
}

func (tc *TestCase) RemoveContainerIfExists(name string) {
	tc.t.Helper()
	ctx := context.Background()
	_, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		return
	}
	_ = tc.DockerClient.ContainerRemove(ctx, name, container.RemoveOptions{Force: true})
}

func (tc *TestCase) AssertNetworkExists(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	_, err := tc.DockerClient.NetworkInspect(ctx, name, network.InspectOptions{})
	if err != nil {
		tc.t.Errorf("network %q not found: %v", name, err)
	}
	return tc
}

func (tc *TestCase) AssertContainerInNetwork(containerName, networkName string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	if _, ok := info.NetworkSettings.Networks[networkName]; !ok {
		tc.t.Errorf("container %q is not attached to network %q", containerName, networkName)
	}
	return tc
}

// AssertContainerImage checks the image reference the container was created
// with — Config.Image is the exact string handed to Docker at create time.
func (tc *TestCase) AssertContainerImage(containerName, expectedImage string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	if info.Config.Image != expectedImage {
		tc.t.Errorf("container %q image = %q, want %q", containerName, info.Config.Image, expectedImage)
	}
	return tc
}

func (tc *TestCase) AssertContainerEnvVar(containerName, key, expectedValue string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	for _, entry := range info.Config.Env {
		k, v, _ := strings.Cut(entry, "=")
		if k == key {
			if v != expectedValue {
				tc.t.Errorf("container %q env %q = %q, want %q", containerName, key, v, expectedValue)
			}
			return tc
		}
	}
	tc.t.Errorf("container %q missing env var %q", containerName, key)
	return tc
}

func (tc *TestCase) AssertContainerEnvVarNotEmpty(containerName, key string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, containerName)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", containerName, err)
		return tc
	}
	for _, entry := range info.Config.Env {
		k, v, _ := strings.Cut(entry, "=")
		if k == key {
			if v == "" {
				tc.t.Errorf("container %q env %q is empty", containerName, key)
			}
			return tc
		}
	}
	tc.t.Errorf("container %q missing env var %q", containerName, key)
	return tc
}

func (tc *TestCase) AssertContainerNotRunning(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		// Container not found — that's the expected state
		return tc
	}
	if info.State.Status == "running" {
		tc.t.Errorf("container %q is still running, expected it to be stopped or removed", name)
	}
	return tc
}

func (tc *TestCase) AssertNetworkNotExists(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	_, err := tc.DockerClient.NetworkInspect(ctx, name, network.InspectOptions{})
	if err == nil {
		tc.t.Errorf("network %q still exists, expected it to be removed", name)
	}
	return tc
}

// AssertContainerPublishesOnLoopback asserts the container publishes
// hostPort→containerPort bound strictly to 127.0.0.1.
func (tc *TestCase) AssertContainerPublishesOnLoopback(name, hostPort, containerPort, proto string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		tc.t.Fatalf("container %q not found: %v", name, err)
	}
	key := nat.Port(containerPort + "/" + proto)
	for _, binding := range info.HostConfig.PortBindings[key] {
		if binding.HostPort == hostPort {
			if binding.HostIP != "127.0.0.1" {
				tc.t.Fatalf("container %q binding %s: HostIp = %q, want \"127.0.0.1\"", name, hostPort, binding.HostIP)
			}
			return tc
		}
	}
	tc.t.Fatalf("container %q missing loopback binding %s → %s/%s\nbindings: %+v", name, hostPort, containerPort, proto, info.HostConfig.PortBindings)
	return tc
}

// AssertContainerDoesNotPublishPort asserts no binding on the container uses
// the given host port.
func (tc *TestCase) AssertContainerDoesNotPublishPort(name, hostPort string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		tc.t.Fatalf("container %q not found: %v", name, err)
	}
	for key, bindings := range info.HostConfig.PortBindings {
		for _, binding := range bindings {
			if binding.HostPort == hostPort {
				tc.t.Fatalf("container %q still publishes host port %s (on %s)", name, hostPort, key)
			}
		}
	}
	return tc
}

// AssertContainerHasNoPortBindings asserts the container publishes nothing.
func (tc *TestCase) AssertContainerHasNoPortBindings(name string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		tc.t.Fatalf("container %q not found: %v", name, err)
	}
	if len(info.HostConfig.PortBindings) != 0 {
		tc.t.Fatalf("container %q should have no port bindings, got: %+v", name, info.HostConfig.PortBindings)
	}
	return tc
}

func (tc *TestCase) AssertContainerPublishesPort(name, hostPort, containerPort, proto string) *TestCase {
	tc.t.Helper()
	ctx := context.Background()
	info, err := tc.DockerClient.ContainerInspect(ctx, name)
	if err != nil {
		tc.t.Fatalf("container %q not found: %v", name, err)
	}
	key := nat.Port(containerPort + "/" + proto)
	bindings, exists := info.HostConfig.PortBindings[key]
	if exists {
		for _, binding := range bindings {
			if binding.HostPort == hostPort {
				return tc
			}
		}
	}
	// Binding not found — list all actual bindings for debugging
	var allBindings []string
	for k, v := range info.HostConfig.PortBindings {
		for _, binding := range v {
			allBindings = append(allBindings, "  "+string(k)+" → HostPort:"+binding.HostPort)
		}
	}
	var bindingStr string
	if len(allBindings) > 0 {
		bindingStr = "\nActual bindings:\n" + strings.Join(allBindings, "\n")
	} else {
		bindingStr = "\nNo port bindings found"
	}
	tc.t.Fatalf("container %q missing port binding %s → %s:%s%s", name, hostPort, containerPort, proto, bindingStr)
	return tc
}

// AssertContainerLabels asserts the container carries each label with the given value.
func (tc *TestCase) AssertContainerLabels(name string, want map[string]string) *TestCase {
	tc.t.Helper()
	info, err := tc.DockerClient.ContainerInspect(context.Background(), name)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", name, err)
		return tc
	}
	for key, value := range want {
		got, ok := info.Config.Labels[key]
		if !ok {
			tc.t.Errorf("container %q missing label %q", name, key)
			continue
		}
		if got != value {
			tc.t.Errorf("container %q label %q = %q, want %q", name, key, got, value)
		}
	}
	return tc
}

func (tc *TestCase) AssertContainerCmd(name string, want []string) *TestCase {
	tc.t.Helper()
	info, err := tc.DockerClient.ContainerInspect(context.Background(), name)
	if err != nil {
		tc.t.Errorf("container %q not found: %v", name, err)
		return tc
	}
	if strings.Join(info.Config.Cmd, "\x00") != strings.Join(want, "\x00") {
		tc.t.Errorf("container %q Cmd = %q, want %q", name, info.Config.Cmd, want)
	}
	return tc
}
