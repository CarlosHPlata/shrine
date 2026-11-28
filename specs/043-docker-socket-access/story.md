# Docker socket access for log collectors

Issue: #71

## Story
As a team running a log collector (Alloy, Promtail, Vector, Fluent Bit) on Shrine, I want to give that workload read-only access to the Docker socket, so that it can collect the logs of every other container without each service shipping its own logs.

## Acceptance criteria
- [ ] Given a team with `quotas.allowDockerSocket: true` and an Application or Resource with `dockerSocket: readOnly`, when I deploy, then the container has `/var/run/docker.sock` mounted read-only and can list and read the logs of other containers.
- [ ] Given a team without `quotas.allowDockerSocket: true`, when I deploy a workload with `dockerSocket: readOnly`, then the deploy fails before anything is created, with an error naming the workload and the missing permission.
- [ ] Given a workload with `dockerSocket: readOnly`, when I run `shrine deploy --dry-run`, then the output shows the read-only socket mount.
- [ ] Given a deployed workload, when I add or remove `dockerSocket` and deploy again, then its container is recreated with or without the mount; workloads whose manifest didn't change are left alone.

## Plan
- Manifest: add the optional `dockerSocket` field to the spec that Applications and Resources share, and reject any value other than `readOnly`.
- Team: add `quotas.allowDockerSocket`, off by default, and check it when the deploy is planned, as `allowedResourceTypes` is checked.
- Planner to engine: turn the field into a read-only mount of `/var/run/docker.sock` from the host to the same path in the container, next to the managed volumes.
- Backends: Docker binds the socket read-only; dry-run prints it. The mount is part of the container config hash, so changing it recreates the container.
- Docs: add the field to the manifest schema reference and the permission to the team reference, plus a short note on the security impact.

## Out of scope
- Documenting the `shrine.team`, `shrine.resource` and `shrine.kind` labels as stable (separate backlog story).
- Read-write socket access.
- Bind mounts of any other host path; the managed-volumes-only rule still holds.
- Rootless or custom `DOCKER_HOST` socket paths.
- A logging-driver option or a logs plugin that deploys a collector.
