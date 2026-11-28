---
title: "Manifest schema"
description: "Field-by-field reference for Team, Resource, and Application manifests."
weight: 10
---

## Overview

Every Shrine manifest must begin with `apiVersion: shrine/v1` and a `kind` field. Three kinds exist: **Team** (a namespace with quotas), **Resource** (a managed dependency with typed outputs), and **Application** (a deployable container with routing and dependency injection).

All manifests carry `metadata.name` (required on all kinds) and `metadata.owner` (required on Resource and Application; the owning Team name).

Validation is multi-error: all field errors are collected and reported together before any deployment begins.


## Team

A Team defines a namespace with resource quotas. Register teams with `shrine apply teams` before deploying Applications or Resources that reference them.

```yaml
apiVersion: shrine/v1
kind: Team
metadata:
  name: <string>         # required
spec:
  displayName: <string>  # required
  contact: <string>      # required — e.g. admin@example.com
  quotas:
    maxApps: <int>
    maxResources: <int>
    allowedResourceTypes:
      - <string>
    allowDockerSocket: <bool>
  registryUser: <string>
```

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `metadata.name` | yes | — | Unique identifier for the team. Used as the Docker network suffix. |
| `spec.displayName` | yes | — | Human-readable name shown in status output. |
| `spec.contact` | yes | — | Contact address for the team (for documentation purposes). |
| `spec.quotas.maxApps` | no | 0 (unlimited) | Maximum number of Application manifests the team may deploy. |
| `spec.quotas.maxResources` | no | 0 (unlimited) | Maximum number of Resource manifests the team may deploy. |
| `spec.quotas.allowedResourceTypes` | no | any | Restricts which resource types (e.g. `postgres`) are permitted. |
| `spec.quotas.allowDockerSocket` | no | `false` | Lets the team's workloads set `spec.dockerSocket: readOnly`. Off by default: Docker socket access is close to root on the host. |
| `spec.registryUser` | no | — | Docker registry username associated with this team. |

## Resource

A Resource is a managed dependency container (Postgres, Redis, etc.). It declares two distinct blocks: **`env`** is the container's runtime configuration (the same shape as an Application's `env`, plus `generated` secrets); **`outputs`** is a pure export allowlist of what other manifests may consume via `valueFrom`.

The two blocks flow to different places and never overlap: `env` is injected into the resource's own container; `outputs` is published only to consumers. **An output is never set as an environment variable on the resource's own container** — even a template output like `url` exists solely for consumers. If the resource container itself needs a value, declare it under `env`; to also expose it, list its name under `outputs`.

```yaml
apiVersion: shrine/v1
kind: Resource
metadata:
  name: <string>    # required
  owner: <string>   # required — team name
  access:
    - <team-name>   # teams allowed to consume outputs
spec:
  type: <string>    # required — e.g. postgres
  version: <string> # required unless imagePullPolicy is Pinned — e.g. "16"
  port: <int>
  image: <string>
  env:                         # runtime configuration → the container's environment
    - name: <string>
      value: <string>         # static value
      valueFrom: <string>     # vault:<project>/<env>/<key>, or another manifest's exported output
      template: <string>      # Go text/template over sibling env + {{.team}}/{{.name}}/{{.host}}/{{.port}}
      generated: <bool>       # generate a random secret at deploy time
  outputs:                     # export allowlist → what consumers may read
    - name: <string>          # re-export an env var by name, or the built-in host/port
      template: <string>      # OR a derived value over env vars + {{.host}}/{{.port}}/{{.team}}/{{.name}}
  networking:
    exposeToPlatform: <bool>
  volumes:
    - name: <string>
      mountPath: <string>
  command: [<string>, ...]     # replaces the image's default command; entrypoint kept
  imagePullPolicy: <Always|IfNotPresent|Pinned>
```

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `metadata.name` | yes | — | Unique identifier within the owning team. |
| `metadata.owner` | yes | — | Team that owns this resource. |
| `metadata.access[]` | no | — | Additional teams that may reference this resource's outputs. |
| `spec.type` | yes | — | Resource type string (e.g. `postgres`, `redis`). |
| `spec.version` | yes, unless `imagePullPolicy` is `Pinned` | — | Version tag passed to the resource image. Under `Pinned` it is omitted or `latest`; see [Image pull policy](#image-pull-policy). |
| `spec.port` | no | — | Override the default port for this resource type. Required when `port` is exported. |
| `spec.image` | no | — | Override the default image for this resource type. |
| `spec.env[].name` | yes | — | Env var name. Must not be a reserved built-in (`host`, `port`, `team`, `name`); unique within the resource. |
| `spec.env[].value` | no† | — | Static string value. |
| `spec.env[].valueFrom` | no† | — | `vault:<project>/<environment>/<secret-name>` (see [Secrets vault guide](/guides/secrets-vault/#how-the-project-component-is-resolved)), or another manifest's exported output (`resource.<name>.<exportedKey>` / `application.<name>.<host\|port>`). |
| `spec.env[].template` | no† | — | Go `text/template` referencing sibling env names plus the built-ins `{{.team}}`/`{{.name}}`/`{{.host}}`/`{{.port}}` (`{{.port}}` requires `spec.port`). e.g. `redis://{{.host}}:{{.port}}` to give the container its own connection string. |
| `spec.env[].generated` | no† | — | Generate a random secret at deploy time, persisted across redeploys. |
| `spec.outputs[].name` | yes | — | Exported key. A bare name re-exports a declared env var, or the built-in `host`/`port`. |
| `spec.outputs[].template` | no | — | Go `text/template` for a derived export, referencing any declared env var (exported or not) plus `{{.host}}`/`{{.port}}`/`{{.team}}`/`{{.name}}`, e.g. `postgres://postgres:{{.POSTGRES_PASSWORD}}@{{.host}}:{{.port}}/{{.POSTGRES_DB}}`. |
| `spec.dependencies[]` | no | — | Explicit deploy-order dependencies (same shape as an Application's). Same-team `valueFrom` references are inferred automatically. |
| `spec.networking.exposeToPlatform` | no | `false` | Attach the resource to the shared platform network so gateway plugins can reach it. |
| `spec.volumes[].name` | yes (per entry) | — | Logical volume name; must be unique within the manifest. |
| `spec.volumes[].mountPath` | yes (per entry) | — | Absolute path inside the container. |
| `spec.command` | no | the image's default command | List of strings that replaces the image's default command (Docker `CMD`); the image's entrypoint is kept. See [`spec.command`](#speccommand). |
| `spec.dockerSocket` | no | — | Only `readOnly`: mounts the host's `/var/run/docker.sock` read-only at the same path. Requires the team's `quotas.allowDockerSocket`; otherwise the deploy fails before anything is created. Adding or removing it recreates the container. A collector can select containers by their [labels](#container-labels). |
| `spec.imagePullPolicy` | no | the `imagePullPolicy` default in `config.yml` when set; else `Always` for `:latest` or no tag, `IfNotPresent` otherwise | Image pull policy: `Always`, `IfNotPresent`, or `Pinned`. See [Image pull policy](#image-pull-policy). |

† Each `env` entry must set exactly one of `value`, `valueFrom`, `template`, or `generated`.

**Strict allowlist.** Other manifests may consume only keys listed in `outputs`. An env var that is not exported is private to the resource — though an operator may deliberately fold a private value into an exported `template`. An `outputs` entry may **not** set `value`/`valueFrom`/`generated` — those fields are deprecated on outputs; declare them under `env` and list the name under `outputs` to export it. (Pre-split manifests that set those on an output are rejected at plan time with a migration error.)

See the [Wiring env and outputs guide](/guides/wiring-env-and-outputs/) for a walkthrough.

## Application

An Application is a deployable container with routing, env injection, and dependency wiring.

```yaml
apiVersion: shrine/v1
kind: Application
metadata:
  name: <string>   # required
  owner: <string>  # required — team name
spec:
  image: <string>  # required
  port: <int>      # required
  replicas: <int>
  routing:
    domain: <string>
    pathPrefix: <string>
    aliases:
      - host: <string>
        pathPrefix: <string>
        stripPrefix: <bool>
        tls: <bool>
  dependencies:
    - kind: Resource
      name: <string>
      owner: <string>
  env:
    - name: <string>
      value: <string>
      valueFrom: resource.<name>.<output>
      template: <string>
  networking:
    exposeToPlatform: <bool>
    publish: <bool> | {hostPort: <int>}
  volumes:
    - name: <string>
      mountPath: <string>
  command: [<string>, ...]     # replaces the image's default command; entrypoint kept
  imagePullPolicy: <Always|IfNotPresent|Pinned>
```

### Application top-level fields

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `metadata.name` | yes | — | Unique identifier within the owning team. Used as the container name suffix. |
| `metadata.owner` | yes | — | Team that owns this application. |
| `spec.image` | yes | — | Docker image reference (e.g. `nginx:alpine`). |
| `spec.port` | yes | — | Port the container listens on. |
| `spec.replicas` | no | 1 | Number of container instances to run. |
| `spec.networking.exposeToPlatform` | no | `false` | Attach the container to the platform network and include it in Traefik routing generation. |
| `spec.networking.publish` | no | not published | Publish the container's `spec.port` on the host's loopback interface (`localhost:<port>`). See [`spec.networking.publish`](#specnetworkingpublish). |
| `spec.command` | no | the image's default command | List of strings that replaces the image's default command (Docker `CMD`); the image's entrypoint is kept. See [`spec.command`](#speccommand). |
| `spec.dockerSocket` | no | — | Only `readOnly`: mounts the host's `/var/run/docker.sock` read-only at the same path. Requires the team's `quotas.allowDockerSocket`; otherwise the deploy fails before anything is created. Adding or removing it recreates the container. A collector can select containers by their [labels](#container-labels). |
| `spec.imagePullPolicy` | no | the `imagePullPolicy` default in `config.yml` when set; else `Always` for `:latest` or no tag, `IfNotPresent` otherwise | Image pull policy: `Always`, `IfNotPresent`, or `Pinned`. See [Image pull policy](#image-pull-policy). |

### `spec.routing`

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `routing.domain` | no | — | Primary hostname. Required when `routing.aliases` is set. |
| `routing.pathPrefix` | no | — | URL path prefix for the primary-domain router. |
| `routing.aliases[]` | no | — | Additional hostnames / path prefixes (see below). Requires `routing.domain`. |

### `spec.routing.aliases[]`

| Field | Required | Default | Description |
|-------|----------|---------|-------------|
| `host` | yes | — | Hostname the alias router matches. Must be non-empty. |
| `pathPrefix` | no | — | URL path prefix; router matches paths at or below it. |
| `stripPrefix` | no | `true` (when `pathPrefix` is set) | Remove the prefix before forwarding. Set `false` for backends that own their basePath (e.g. Next.js). No-op when `pathPrefix` is absent. |
| `tls` | no | `false` | Attach this alias router to the `websecure` entrypoint and emit `tls: {}`. Only valid inside alias entries. |

### `spec.networking.publish`

Publishes the application's `spec.port` on the host at `localhost:<port>`, bound strictly to the loopback interface (`127.0.0.1`) — other machines cannot reach it. Two forms:

```yaml
networking:
  publish: true          # automatic — shrine assigns a free port from 30000–32767
```

```yaml
networking:
  publish:
    hostPort: 8080       # explicit host port
```

`publish: false` and omitting the field are equivalent: nothing is published.

| Form | Valid values | Behavior |
|------|--------------|----------|
| `publish: true` | — | A free port from the automatic range **30000–32767** is assigned on first deploy and reported in the deploy output. |
| `publish: {hostPort: N}` | `1024–65535`, excluding `30000–32767` | The exact port `N` is claimed. The privileged range (< 1024) is rejected, and the automatic range is reserved exclusively for automatic assignment. |

**Port stability.** An automatically assigned port is persisted and stays identical across redeploys, container recreation, and `shrine teardown` — scripts pointing at `localhost:<port>` keep working. The allocation is released only by `shrine delete application <name>` or `shrine delete team <name>`.

**Conflicts fail fast.** At both `shrine deploy --dry-run` and `shrine deploy`, before anything changes, the deploy is rejected when an explicit `hostPort`: duplicates another explicit claim in the manifest set, matches a port the Traefik gateway occupies (its entrypoints and dashboard), or matches a port already allocated to a *different* application. Every conflict is reported in a single invocation. An application re-claiming its own persisted port is not a conflict. Ports held by processes outside shrine's knowledge cannot be detected up front; those surface as a container start error.

**Interplay with `exposeToPlatform`.** Publishing alone is a complete declaration — it implies attachment to the platform network, with no second option required. The reverse implication never holds, and publishing grants no cross-team rights:

| `exposeToPlatform` | `publish` | On platform network | Host port published | Other teams may depend on it |
|---|---|---|---|---|
| off | off | no | no | no |
| on | off | yes | no | yes |
| off | on | yes (implied) | yes | no |
| on | on | yes | yes | yes |

Routing (`spec.routing`) still requires `exposeToPlatform: true` — publishing a port on localhost does not put an application behind the gateway.

See the [Publish on localhost guide](/guides/publish-localhost/) for a walkthrough.

### `spec.env[]`

Each env var must set exactly one of `value`, `valueFrom`, or `template`.

| Field | Description |
|-------|-------------|
| `name` | Environment variable name passed to the container. |
| `value` | Static string value. |
| `valueFrom` | Reference to a Resource output (`resource.<resource-name>.<output-name>`) or a vault secret (`vault:<project>/<environment>/<secret-name>` — project may be a name, slug, or UUID; see the [Secrets vault guide](/guides/secrets-vault/)). |
| `template` | Go `text/template` expression; can reference other env vars or resource outputs by name. |

### `spec.command`

`spec.command` is optional on both Applications and Resources. It replaces the image's default command (Docker `CMD`), as Docker Compose's `command` does. The image's entrypoint is kept, so on an image that declares one, the list becomes the entrypoint's arguments. Without `command` the container runs the image's default, exactly as before.

```yaml
spec:
  image: node:22
  port: 3000
  command: ["npm", "run", "worker"]
```

- Only the list form is accepted. A plain string (`command: npm start`), an empty list, or an empty item is rejected before anything is deployed, with a message naming the manifest and the field.
- Adding, changing, or removing `command` recreates the container on the next deploy; an unchanged `command` leaves it alone.
- Items are passed to Docker as written: no templating and no `valueFrom` substitution.

### Image pull policy

`spec.imagePullPolicy` decides who owns the version an artifact runs. It takes one of three values. The effective policy of an artifact is decided in this order: the manifest's own field; else the `imagePullPolicy` default in `config.yml` when it is set; else a rule derived from the image reference, `Always` for `latest` or no tag and `IfNotPresent` for any other tag. A `Pinned` default therefore holds every manifest that names no policy to the rules below.

| Value | Who owns the version | What deploy does |
|-------|----------------------|------------------|
| `Always` | the manifest | Pulls the image on every deploy, so a `latest` tag floats. |
| `IfNotPresent` | the manifest | Reuses the local image when present and pulls only when it is absent. |
| `Pinned` | Shrine | Resolves the newest version once and keeps that exact version until you release it. |

Under `Pinned` the manifest names only the repository, never a fixed version:

- an Application `spec.image` has no tag or the tag `latest`;
- a Resource omits `spec.version` or sets it to `latest`, and a Resource `spec.image` override, when present, follows the Application rule;
- a reference to an exact version, the registry digest (`repo@sha256:…`), is a fixed version and is rejected.

A violation is reported with the manifest's other validation errors, before anything is deployed:

```text
application "web": spec.image "ghcr.io/me/web:1.2" names a fixed version but the image pull policy is Pinned; use "ghcr.io/me/web" or "ghcr.io/me/web:latest"
resource "db": spec.version "16" names a fixed version but the image pull policy is Pinned; omit it or use "latest"
```

When the policy came from the configuration default rather than the manifest, the message names the setting and the two ways out instead:

```text
resource "db": spec.version "16" names a fixed version but the image pull policy is Pinned (from config.yml imagePullPolicy); set spec.imagePullPolicy on the manifest or change the default
```

**The pin lifecycle.** The [Managing image versions](/guides/image-versions/) guide walks through every step below with a worked example. The first deploy of a `Pinned` artifact pulls the newest version of its repository, deploys it, and records a pin: the exact version (the registry digest), the readable version it was resolved from, and the date. Every later deploy runs the pinned exact version, fetching it by digest only when the host no longer has it and never consulting the tag again, across a plain redeploy, a redeploy that recreates the container, a teardown followed by a deploy, and a wiped local image cache. Deploy output says which happened: `📌 Pinned shop.api at latest@3f2a9c1b4d7e` on the first deploy, `📌 Using pinned shop.api latest@3f2a9c1b4d7e (since 2026-10-01)` afterwards. `shrine deploy --dry-run` previews the decision without writing anything.

Only four things release a pin: `shrine delete application <name>`, `shrine delete resource <name>`, `shrine delete team <name>`, and a deploy of the artifact under `Always` or `IfNotPresent`. After a release, the next `Pinned` deploy is a first deploy again and records a fresh pin.

**Moving a pin.** `shrine bump application <name>` and `shrine bump resource <name>` move a `Pinned` artifact to a chosen version: a readable version such as `-v 17` or `-v v1.4.0`, or an exact version `-v sha256:…`. Without `-v` they move it to the newest version. The repository always comes from the manifest. The bump verifies that the version exists in the registry, records the new pin, prints the previous and the new version, and touches no container, so the next `shrine deploy` applies it. Rolling back is a bump to the earlier version. A manifest-owned artifact (`Always`, `IfNotPresent`) is refused, because its version is changed by editing the manifest. An artifact that was never deployed can be bumped, so its first deploy runs the chosen version. `--dry-run` prints the reference that would be resolved and writes nothing.

```text
$ shrine bump resource shop-db -v 17
…
Bumped shop/shop-db: 16@2d6f0b8e4a1c -> 17@9c1b4d7e3f2a; run "shrine deploy" to apply
```

If the registry no longer serves a pinned exact version and the host does not have it either, the deploy stops before any container or network is touched and names the artifact, the exact version, and the `shrine bump` command to run. See [Troubleshooting](/troubleshooting/#a-deploy-stops-because-a-pinned-version-is-no-longer-served).

**Reading what is pinned.** `shrine get deployed` (and `get applications`, `get resources`) shows a pinned artifact's version as the readable version it was resolved from, `@`, and the first twelve characters of the exact version, for example `latest@3f2a9c1b4d7e`; a manifest-owned artifact shows the reference its manifest named. `shrine describe app <name>` and `describe resource <name>` show the full exact version with the readable form and the date it was pinned on a `Pinned:` line, and the image the running container was started from on a `Running image:` line, so a `Pinned:` that differs from `Running image:` is a pin that has been recorded but not yet deployed (the result of a `bump`). `shrine status` shows the running image in an IMAGE column beside the running state. `get` needs no container runtime; `describe` prints `Running image: unavailable` when the runtime cannot be reached and still succeeds. Pins of artifacts that are not deployed are never shown.

After the bump to 17 shown above, and before the deploy that applies it, the two lines differ:

```text
$ shrine get resources --team shop
TEAM                 NAME                           KIND            VERSION                                  CONTAINER ID
----------------------------------------------------------------------------------------------------------------------------
shop                 cache                          Resource        redis:7.4                                7a3e5c9b1d2f
shop                 shop-db                        Resource        17@9c1b4d7e3f2a                          5d0a11c3b2e4
```

```text
$ shrine describe resource shop-db
…
Pinned:       postgres@sha256:9c1b4d7e3f2abafaeca130ff41ae79c7f98018fd87e177d20f90c7d5b32c63f1 (17@9c1b4d7e3f2a, 2026-10-20)
Running image: postgres@sha256:2d6f0b8e4a1c5e953124e2943a0ef520833a53ec00009a6c756237ef124ab460
…
```

## Container labels

Shrine sets these labels on every container it creates. Log collectors and other tools that discover containers through the Docker API, such as Grafana Alloy's `discovery.docker`, can use them to select and label containers.

| Label | Value | Example |
|-------|-------|---------|
| `shrine.team` | The owning team's name (`metadata.owner`). | `payments` |
| `shrine.resource` | The workload's `metadata.name`, for Applications as well as Resources. | `checkout-api` |
| `shrine.kind` | The manifest kind: `Application` or `Resource`. | `Application` |

**Stability.** These labels are stable: they won't be renamed or removed without a deprecation notice first.

## Templating

Shrine resolves `valueFrom` references, vault-sourced values, and `template` expressions at deploy time using Go `text/template`. Vault secrets (any `valueFrom` field whose value starts with the `vault:` prefix) are fetched from the configured secrets plugin and treated as resolved string values before template expressions are evaluated. The dependency graph is topologically sorted (Kahn's algorithm) so all three resolution mechanisms — `valueFrom`, vault fetch, and `template` — resolve in the correct order. Circular references are a validation error.

## Examples

### Team

```yaml
apiVersion: shrine/v1
kind: Team
metadata:
  name: platform
spec:
  displayName: "Platform Team"
  contact: platform@example.com
  quotas:
    maxApps: 10
    maxResources: 5
    allowedResourceTypes:
      - postgres
      - redis
```

### Resource

```yaml
apiVersion: shrine/v1
kind: Resource
metadata:
  name: app-db
  owner: platform
spec:
  type: postgres
  version: "16"
  port: 5432
  env:
    - name: POSTGRES_DB
      value: app
    - name: password
      generated: true        # private to the resource container
  outputs:
    - name: host
    - name: port
    - name: url
      template: "postgres://postgres:{{.password}}@{{.host}}:{{.port}}/{{.POSTGRES_DB}}"
```

### Application

```yaml
apiVersion: shrine/v1
kind: Application
metadata:
  name: api
  owner: platform
spec:
  image: my-api:1.2.3
  port: 8080
  routing:
    domain: api.home.lab
    aliases:
      - host: gateway.tailnet.ts.net
        pathPrefix: /api
        stripPrefix: true
  dependencies:
    - kind: Resource
      name: app-db
      owner: platform
  env:
    - name: DATABASE_URL
      valueFrom: resource.app-db.url
  networking:
    exposeToPlatform: true
```
