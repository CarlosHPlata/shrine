package engine

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/CarlosHPlata/shrine/internal/manifest"
	"github.com/CarlosHPlata/shrine/internal/planner"
	"github.com/CarlosHPlata/shrine/internal/resolver"
	"github.com/CarlosHPlata/shrine/internal/topo"
)

type Engine struct {
	Container ContainerBackend
	Routing   RoutingBackend
	DNS       DNSBackend
	Resolver  resolver.Resolver
	Observer  Observer
}

func (engine *Engine) emitErr(name string, fields map[string]string, err error) error {
	if fields == nil {
		fields = map[string]string{}
	}
	fields["error"] = err.Error()
	engine.Observer.OnEvent(Event{Name: name, Status: StatusError, Fields: fields})
	return err
}

func (engine *Engine) ExecuteDeploy(steps []planner.PlannedStep, set *planner.ManifestSet) error {
	if engine.Observer == nil {
		engine.Observer = NoopObserver{}
	}

	// Resolved before the platform network so an unresolvable reference
	// changes nothing (spec 032).
	images, err := engine.resolveImages(set, steps)
	if err != nil {
		return err
	}

	// 1. Pre-resolve every resource up-front so applications can reference their
	// exports via valueFrom regardless of deploy order.
	deps := resolver.ResolvedDependencies{
		Resources:    make(map[string]map[string]string, len(set.Resources)),
		Applications: make(map[string]map[string]string, len(set.Applications)),
	}

	if err := engine.Container.CreatePlatformNetwork(); err != nil {
		return engine.emitErr("network.create", map[string]string{"name": "platform"},
			fmt.Errorf("creating platform network: %w", err))
	}

	// Synthesize app built-ins up-front so resources and apps alike can
	// reference them via valueFrom.
	for name, app := range set.Applications {
		deps.Applications[name] = map[string]string{
			"host": app.Metadata.Owner + "." + app.Metadata.Name,
			"port": strconv.Itoa(app.Spec.Port),
		}
	}

	// Resolve resources in dependency order so a resource may read another
	// resource's exports. deps.Resources holds each resource's exported
	// interface; resourceEnv holds the container environment.
	resourceEnv, err := engine.resolveResources(set, deps)
	if err != nil {
		return err
	}

	for _, step := range steps {
		image := images[resolvedImageKey(step.Kind, step.Name)]

		if step.Kind == manifest.ResourceKind {
			err := engine.deployResource(set, step, resourceEnv[step.Name], image)
			if err != nil {
				return err
			}
		}

		if step.Kind == manifest.ApplicationKind {
			err := engine.deployApplication(set, step, deps, image)
			if err != nil {
				return err
			}
		}
	}

	if err := engine.finalizeRouting(); err != nil {
		return err
	}
	return nil
}

func (engine *Engine) ExecuteTeardown(team string, steps []planner.PlannedStep) error {
	if engine.Observer == nil {
		engine.Observer = NoopObserver{}
	}

	for _, step := range steps {
		err := engine.teardownKind(step.Kind, team, step)
		if err != nil {
			return err
		}
	}

	if err := engine.finalizeRouting(); err != nil {
		return err
	}

	if err := engine.Container.RemoveNetwork(team); err != nil {
		return engine.emitErr("network.remove", map[string]string{"team": team},
			fmt.Errorf("removing network for team %q: %w", team, err))
	}
	return nil
}

func (engine *Engine) finalizeRouting() error {
	if engine.Routing == nil {
		return nil
	}
	engine.Observer.OnEvent(Event{Name: "routing.finalize", Status: StatusStarted})
	if err := engine.Routing.Finalize(); err != nil {
		return engine.emitErr("routing.finalize", nil,
			fmt.Errorf("routing finalize: %w", err))
	}
	engine.Observer.OnEvent(Event{Name: "routing.finalize", Status: StatusInfo})
	return nil
}

func (engine *Engine) deployApplication(
	set *planner.ManifestSet,
	step planner.PlannedStep,
	deps resolver.ResolvedDependencies,
	image ResolvedImage,
) error {
	application := set.Applications[step.Name]

	engine.Observer.OnEvent(Event{
		Name:   "application.deploy",
		Status: StatusStarted,
		Fields: map[string]string{"name": step.Name, "owner": application.Metadata.Owner},
	})

	// 1. Resolve env: static values and valueFrom references.
	envMap, err := engine.Resolver.ResolveApplication(application, deps)
	if err != nil {
		return engine.emitErr("application.resolve", map[string]string{"name": step.Name},
			fmt.Errorf("application %q: %w", step.Name, err))
	}
	env := flattenEnv(envMap)

	// 2. Orchestrate network creation IF IT DOESN'T EXIST
	engine.Observer.OnEvent(Event{
		Name:   "network.ensure",
		Status: StatusInfo,
		Fields: map[string]string{"owner": application.Metadata.Owner},
	})
	if err := engine.Container.CreateNetwork(application.Metadata.Owner); err != nil {
		return engine.emitErr("network.ensure", map[string]string{"owner": application.Metadata.Owner, "name": step.Name},
			fmt.Errorf("application %q: %w", step.Name, err))
	}

	// 3. Create the container
	volumes := make([]VolumeMount, len(application.Spec.Volumes))
	for i, v := range application.Spec.Volumes {
		volumes[i] = VolumeMount{
			Name:      v.Name,
			MountPath: v.MountPath,
		}
	}

	engine.Observer.OnEvent(Event{
		Name:   "container.create",
		Status: StatusInfo,
		Fields: map[string]string{"team": application.Metadata.Owner, "name": application.Metadata.Name},
	})
	op := CreateContainerOp{
		Team:             application.Metadata.Owner,
		Name:             application.Metadata.Name,
		Kind:             manifest.ApplicationKind,
		Image:            application.Spec.Image,
		ResolvedRef:      image.Ref,
		ImageID:          image.ImageID,
		Network:          application.Metadata.Owner,
		Env:              env,
		Volumes:          volumes,
		Command:          application.Spec.Command,
		DockerSocket:     application.Spec.DockerSocket == manifest.DockerSocketReadOnly,
		ExposeToPlatform: application.Spec.Networking.ShouldAttachToPlatform(),
		ImagePullPolicy:  manifest.EffectivePullPolicy(application.Spec.Image, application.Spec.ImagePullPolicy),
	}
	if publish := application.Spec.Networking.Publish; publish != nil {
		op.Publish = &PublishPort{HostPort: publish.HostPort, ContainerPort: application.Spec.Port}
	}
	if err := engine.Container.CreateContainer(op); err != nil {
		return engine.emitErr("container.create", map[string]string{"team": application.Metadata.Owner, "name": application.Metadata.Name},
			fmt.Errorf("application %q: %w", step.Name, err))
	}

	// 4. Write Router
	if application.Spec.Routing.Domain != "" && application.Spec.Networking.ExposeToPlatform && engine.Routing != nil {
		aliasRoutes := resolveAliasRoutes(application.Spec.Routing.Aliases)

		eventFields := map[string]string{
			"domain": application.Spec.Routing.Domain,
			"port":   fmt.Sprintf("%d", application.Spec.Port),
		}
		if len(application.Spec.Routing.Aliases) > 0 {
			eventFields["aliases"] = formatAliasesForLog(aliasRoutes)
		}
		engine.Observer.OnEvent(Event{
			Name:   "routing.configure",
			Status: StatusInfo,
			Fields: eventFields,
		})
		routingOp := WriteRouteOp{
			Team:             application.Metadata.Owner,
			Domain:           application.Spec.Routing.Domain,
			ServiceName:      application.Metadata.Name,
			ServicePort:      application.Spec.Port,
			PathPrefix:       application.Spec.Routing.PathPrefix,
			AdditionalRoutes: aliasRoutes,
		}

		if err := engine.Routing.WriteRoute(routingOp); err != nil {
			return engine.emitErr("routing.configure", map[string]string{"domain": application.Spec.Routing.Domain, "name": step.Name},
				fmt.Errorf("application %q: %w", step.Name, err))
		}
	}

	// 5. Write DNS
	if application.Spec.Routing.Domain != "" && engine.DNS != nil {
		engine.Observer.OnEvent(Event{
			Name:   "dns.register",
			Status: StatusInfo,
			Fields: map[string]string{"domain": application.Spec.Routing.Domain},
		})
		dnsOp := WriteRecordOp{
			Team:       application.Metadata.Owner,
			Name:       application.Spec.Routing.Domain,
			RecordType: "A",
			Value:      "[IP_ADDRESS]",
		}
		if err := engine.DNS.WriteRecord(dnsOp); err != nil {
			return engine.emitErr("dns.register", map[string]string{"domain": application.Spec.Routing.Domain, "name": step.Name},
				fmt.Errorf("application %q: %w", step.Name, err))
		}
	}
	return nil
}

func (engine *Engine) teardownKind(kind string, team string, step planner.PlannedStep) error {
	eventPrefix := strings.ToLower(kind)
	engine.Observer.OnEvent(Event{
		Name:   eventPrefix + ".teardown",
		Status: StatusStarted,
		Fields: map[string]string{"team": team, "name": step.Name},
	})

	op := RemoveContainerOp{
		Team: team,
		Name: step.Name,
	}
	if err := engine.Container.RemoveContainer(op); err != nil {
		return engine.emitErr(eventPrefix+".remove", map[string]string{"team": team, "name": step.Name},
			fmt.Errorf("%s %q: %w", kind, step.Name, err))
	}

	if step.Kind == manifest.ApplicationKind && engine.Routing != nil {
		if err := engine.Routing.RemoveRoute(team, step.Name); err != nil {
			return engine.emitErr(eventPrefix+".routing_remove", map[string]string{"team": team, "name": step.Name},
				fmt.Errorf("%s %q routing: %w", kind, step.Name, err))
		}
	}

	return nil
}

// resolveResources resolves every resource in dependency order, populating
// deps.Resources with each resource's exported interface and returning the
// per-resource container environment keyed by name.
func (engine *Engine) resolveResources(set *planner.ManifestSet, deps resolver.ResolvedDependencies) (map[string]map[string]string, error) {
	order, err := resourceResolutionOrder(set)
	if err != nil {
		return nil, engine.emitErr("resource.resolve", nil,
			fmt.Errorf("ordering resources for resolution: %w", err))
	}

	envByName := make(map[string]map[string]string, len(set.Resources))
	for _, name := range order {
		res := set.Resources[name]
		resolved, err := engine.Resolver.ResolveResource(res, deps)
		if err != nil {
			return nil, engine.emitErr("resource.resolve", map[string]string{"name": name},
				fmt.Errorf("resolving resource %q: %w", name, err))
		}
		// Invariant: Exports are published to consumers only; Env is the
		// container's own environment. They are kept on separate maps and must
		// never be merged — an output is not a resource env var.
		deps.Resources[name] = resolved.Exports
		envByName[name] = resolved.Env
	}
	return envByName, nil
}

// resolveImages asks the backend for every step's image, in step order, and
// stops at the first failure so nothing downstream runs.
func (engine *Engine) resolveImages(set *planner.ManifestSet, steps []planner.PlannedStep) (map[string]ResolvedImage, error) {
	images := make(map[string]ResolvedImage, len(steps))
	for _, step := range steps {
		op := resolveImageOpFor(set, step)
		image, err := engine.Container.ResolveImage(op)
		if err != nil {
			return nil, engine.emitErr("image.resolve", map[string]string{"team": op.Team, "name": op.Name, "ref": op.Image},
				fmt.Errorf("%s %q: %w", strings.ToLower(step.Kind), step.Name, err))
		}
		images[resolvedImageKey(step.Kind, step.Name)] = image
	}
	return images, nil
}

func resolveImageOpFor(set *planner.ManifestSet, step planner.PlannedStep) ResolveImageOp {
	if step.Kind == manifest.ResourceKind {
		resource := set.Resources[step.Name]
		return newResolveImageOp(step.Kind, resource.Metadata, resource.Spec.Image, resource.Spec.ImagePullPolicy)
	}

	application := set.Applications[step.Name]
	return newResolveImageOp(step.Kind, application.Metadata, application.Spec.Image, application.Spec.ImagePullPolicy)
}

func newResolveImageOp(kind string, meta manifest.Metadata, image, declaredPolicy string) ResolveImageOp {
	return ResolveImageOp{
		Team:            meta.Owner,
		Name:            meta.Name,
		Kind:            kind,
		Image:           image,
		ImagePullPolicy: manifest.EffectivePullPolicy(image, declaredPolicy),
	}
}

func resolvedImageKey(kind, name string) string {
	return kind + "/" + name
}

// resourceResolutionOrder topologically orders resources by their
// resource-kind dependencies so a consuming resource resolves after its target.
func resourceResolutionOrder(set *planner.ManifestSet) ([]string, error) {
	graph := make(map[string]map[string]struct{}, len(set.Resources))
	for name, res := range set.Resources {
		d := make(map[string]struct{})
		for _, dep := range res.Spec.Dependencies {
			if dep.Kind != manifest.ResourceKind {
				continue
			}
			if _, ok := set.Resources[dep.Name]; ok {
				d[dep.Name] = struct{}{}
			}
		}
		graph[name] = d
	}
	return topo.Sort(graph)
}

func (engine *Engine) deployResource(set *planner.ManifestSet, step planner.PlannedStep, envMap map[string]string, image ResolvedImage) error {
	resource := set.Resources[step.Name]

	engine.Observer.OnEvent(Event{
		Name:   "resource.deploy",
		Status: StatusStarted,
		Fields: map[string]string{"name": step.Name, "type": resource.Spec.Type},
	})

	// 1. Flatten the resolved env into KEY=VALUE entries for the container.
	env := flattenEnv(envMap)

	// 2. Orchestrate network creation
	engine.Observer.OnEvent(Event{
		Name:   "network.ensure",
		Status: StatusInfo,
		Fields: map[string]string{"owner": resource.Metadata.Owner},
	})
	if err := engine.Container.CreateNetwork(resource.Metadata.Owner); err != nil {
		return engine.emitErr("network.ensure", map[string]string{"owner": resource.Metadata.Owner, "name": step.Name},
			fmt.Errorf("resource %q: %w", step.Name, err))
	}

	// 3. Create the container
	volumes := make([]VolumeMount, len(resource.Spec.Volumes))
	for i, v := range resource.Spec.Volumes {
		volumes[i] = VolumeMount{
			Name:      v.Name,
			MountPath: v.MountPath,
		}
	}

	engine.Observer.OnEvent(Event{
		Name:   "container.create",
		Status: StatusInfo,
		Fields: map[string]string{"team": resource.Metadata.Owner, "name": resource.Metadata.Name},
	})
	op := CreateContainerOp{
		Team:             resource.Metadata.Owner,
		Name:             resource.Metadata.Name,
		Kind:             manifest.ResourceKind,
		Image:            resource.Spec.Image,
		ResolvedRef:      image.Ref,
		ImageID:          image.ImageID,
		Network:          resource.Metadata.Owner,
		Env:              env,
		Volumes:          volumes,
		Command:          resource.Spec.Command,
		DockerSocket:     resource.Spec.DockerSocket == manifest.DockerSocketReadOnly,
		ExposeToPlatform: resource.Spec.Networking.ExposeToPlatform,
		ImagePullPolicy:  manifest.EffectivePullPolicy(resource.Spec.Image, resource.Spec.ImagePullPolicy),
	}
	if err := engine.Container.CreateContainer(op); err != nil {
		return engine.emitErr("container.create", map[string]string{"team": resource.Metadata.Owner, "name": resource.Metadata.Name},
			fmt.Errorf("resource %q: %w", step.Name, err))
	}
	return nil
}

// flattenEnv converts a map to a sorted KEY=VALUE slice for deterministic output.
func flattenEnv(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(env))
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}

func resolveAliasRoutes(aliases []manifest.RoutingAlias) []AliasRoute {
	routes := make([]AliasRoute, 0, len(aliases))
	for _, alias := range aliases {
		prefix := strings.TrimRight(alias.PathPrefix, "/")
		var strip bool
		if alias.StripPrefix != nil {
			strip = *alias.StripPrefix
		} else {
			strip = prefix != ""
		}
		routes = append(routes, AliasRoute{
			Host:        alias.Host,
			PathPrefix:  prefix,
			StripPrefix: strip,
			TLS:         alias.TLS,
		})
	}
	return routes
}

func formatAliasesForLog(routes []AliasRoute) string {
	entries := make([]string, 0, len(routes))
	for _, r := range routes {
		entry := r.Host
		if r.PathPrefix != "" {
			entry += "+" + r.PathPrefix
		}
		if r.PathPrefix != "" && !r.StripPrefix {
			entry += " (no strip)"
		}
		if r.TLS {
			entry += " (tls)"
		}
		entries = append(entries, entry)
	}
	sort.Strings(entries)
	return strings.Join(entries, ",")
}
