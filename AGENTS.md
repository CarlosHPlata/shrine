# Shrine

Shrine is a Go CLI that orchestrates homelab services via declarative YAML manifests. It manages Docker containers — all driven by `kind: Application` and `kind: Resource` files that intentionally mirror Kubernetes manifest conventions.

## Quick Start

```bash
go build -o shrine .

shrine deploy                              # deploy all manifests (uses specsDir from config)
shrine deploy team team-a                  # deploy only one team's apps and resources
shrine deploy --path ./manifests/          # override specsDir
shrine deploy --dry-run                    # print plan, no side effects
shrine apply -f ./manifests/my-app.yml    # deploy a single manifest
shrine apply teams                         # sync team manifests to state
shrine teardown team-a                     # remove all containers and network for a team
shrine status                              # show all deployed resources
shrine status app my-api                  # show status for a specific app
shrine bump app my-api -v 1.4.0            # pin an app to a version; the next deploy applies it
```

## CLI Reference

### shrine deploy
No positional path argument. Uses --path/-p flag or specsDir from config.yml. Examples: shrine deploy, shrine deploy --path ./manifests/, shrine deploy --dry-run

### shrine deploy team <name>
Reconciles only the apps and resources whose metadata.owner matches <name>. The full specs directory is loaded as resolution context (so cross-team dependencies still resolve), but deploy steps are emitted only for team-owned manifests. Inherits --dry-run and --path from `shrine deploy`. Unknown-team errors list the team names discovered in the directory.

### shrine apply -f <file>
Deploys a single manifest file. Kind is inferred from the YAML kind: field. Uses specsDir (or --path) as resolution context for valueFrom dependencies. Runs the same routing-collision validation as `deploy`, scoped to the applied app: the manifest is rejected (non-zero, same diagnostic) if its routes collide with any app in the specs directory.

### shrine apply teams
Syncs team manifests to state. Uses --path/-p flag or specsDir from config (no longer defaults to .). Exits non-zero and writes nothing to state if any shrine manifest in the directory fails to parse or any Team manifest fails validation; all failures are reported in one run.

### shrine status app/resource <name>
Team is now an optional --team/-t flag, not a required positional argument. Shrine auto-searches all teams; use --team to disambiguate. Examples: shrine status app my-api, shrine status app my-api --team team-a, shrine status resource my-db
The table's IMAGE column shows the image each container was started from (the exact version, shortened to twelve hex characters, for a `Pinned` artifact; the tag reference otherwise) beside IMAGE ID.

### shrine get deployed/applications/resources/teams
Tables are read from state and need no container runtime. `--json` (on these four only; `get config-dir`/`state-dir` reject it) prints one document, `{"data": [...]}`, empty as `{"data": []}`. Workload entries carry `team`, `name`, `kind`, `image`, `pullPolicy`, `version` (the table's VERSION), `pin` (`reference`, `version`, `pinnedAt` in RFC 3339 UTC; `null` unless Pinned with a matching pin), `runningImage` (read live from Docker; `null` when it cannot be read, and the command still succeeds), the full `containerId` and the full `configHash`; a value the table shows as `-` is `""`. Team entries carry `name`, `displayName`, `maxApps`, `maxResources` (numbers). `--team` filters as for the table.

### shrine describe app/resource <name>
Same as status: team is now an optional --team flag, not required. Examples: shrine describe app my-api, shrine describe app my-api --team team-a
Shows `Image:` (the reference the manifest named) and `Pull policy:`; under `Pinned` also a `Pinned:` line (full exact version, readable form, date) and a `Running image:` line read from Docker (`unavailable` when the daemon cannot be reached; the command still succeeds). A `Pinned:` that differs from `Running image:` is a recorded, not yet deployed, pin.

### shrine bump application/resource <name>
Aliases `app` and `res`. Moves a `Pinned` artifact to another version: `-v` takes a readable version (a tag such as `17` or `v1.4.0`) or an exact version (`sha256:…`); without `-v` the newest version is pinned. The repository always comes from the manifest. Resolves and verifies the version in the registry immediately, records the pin in `pins.txt`, prints the previous and the new version, and touches no container; the next `shrine deploy` applies it. Refuses a manifest-owned artifact (the message names the policy, `Always` or `IfNotPresent`) and an unknown name (the message names the manifest directory). Works for an artifact that was never deployed: its first deploy runs the bumped version. --team/-t verifies the manifest's owner (a name is unique per manifest directory); --path/-p as deploy; --dry-run prints the reference that would be resolved and writes nothing. Examples: shrine bump app my-api -v 1.4.0, shrine bump resource my-db -v 17, shrine bump app my-api --dry-run

### shrine delete application/resource <name>
Forgets an application from state: releases its published host-port allocation (see `networking.publish`) and its image pin (see `imagePullPolicy: Pinned`), and drops the stale deployment record. Docker-authoritative — refuses while the container exists (run teardown first). --team/-t is optional (all teams searched, ambiguity errors); supports --dry-run. `shrine delete resource <name>` is the same verb for a resource: it releases the image pin and drops the deployment record (a resource holds no host port), refuses while the container exists, and takes the same `--team` and `--dry-run`. Both verbs release only a pin of their own kind. `shrine delete team <name>` also releases every host port and every image pin the team held.

## Manifest Kinds

### Application

A deployable container. Declares its image, port, dependencies, environment, and routing.

```yaml
apiVersion: shrine/v1
kind: Application
metadata:
  name: hello-api
  owner: team-a
  access:
    - team-b          # teams allowed to consume this app's built-in outputs
spec:
  image: 192.168.1.206:8080/hello-api:latest
  port: 8080
  routing:
    domain: hello-api.home.lab
    pathPrefix: /hello-api
    aliases:                                   # optional; Traefik-only — silently ignored otherwise
      - host: gateway.tail9a6ddb.ts.net
        pathPrefix: /finances                  # required to start with `/`; trailing `/` normalized
        stripPrefix: true                      # default true when pathPrefix is set; set false to forward unchanged
        tls: false                             # optional; when true, generated router uses web + websecure entrypoints
  dependencies:
    - kind: Resource
      name: hello-db
      owner: team-a
    - kind: Application
      name: auth-service
      owner: team-b    # cross-team: producer must set exposeToPlatform: true
  env:
    - name: DATABASE_URL
      valueFrom: resource.hello-db.url        # pull a resolved Resource output
    - name: AUTH_HOST
      valueFrom: application.auth-service.host  # built-in: <owner>.<name>
    - name: AUTH_PORT
      valueFrom: application.auth-service.port  # built-in: spec.port
    - name: AUTH_BASE
      template: "http://{{.AUTH_HOST}}:{{.AUTH_PORT}}"  # composed from sibling env names
    - name: NODE_ENV
      value: production                        # literal
  networking:
    exposeToPlatform: false   # true → joins shrine.platform for cross-team reachability
  volumes:
    - name: uploads
      mountPath: /app/uploads
  command: ["node", "server.js"]   # optional; replaces the image's CMD (entrypoint kept); list form only
```

`command` (Applications and Resources) is an optional list of strings that replaces the image's default command (Docker `CMD`) while keeping its entrypoint. A plain string, an empty list, or an empty item is rejected at validation. The command joins the config hash only when set, so adding, changing, or removing it recreates the container while workloads without one keep their pre-040 hash. See `specs/040-manifest-command/`.

`dockerSocket: readOnly` (Applications and Resources, optional) mounts the host `/var/run/docker.sock` read-only at the same path. It requires the owning team's `quotas.allowDockerSocket: true` (default false) or the deploy fails at plan time naming the workload; it joins the config hash only when set. See issue #71.

Each `env` entry uses exactly one of `value` / `valueFrom` / `template`. `template` is Go `text/template`; it resolves in topological order so a template can reference a sibling env that was itself resolved from `valueFrom`.

Applications expose exactly two built-in outputs to other manifests: `host` (`<owner>.<name>`, the container DNS name) and `port` (`spec.port`). There is no `url` built-in — scheme composition is the consumer's job via `template`.

If the backend handles the path prefix itself (Next.js with `basePath`, Grafana with `root_url`, JupyterLab with `base_url`), set `stripPrefix: false` on the alias — otherwise Shrine strips the prefix before the request reaches the backend, causing redirect loops and asset 404s. The deploy log's `routing.configure` event annotates affected aliases with `(no strip)` so you can confirm the opt-out took effect. See `specs/008-alias-strip-prefix/quickstart.md` for the full diagnosis-and-fix walkthrough.

For TLS-terminated aliases, set `tls: true` to open the routing/entrypoint side only; certificate provisioning, ACME, and HTTPS redirects remain operator-owned via standard Traefik mechanisms (mirrors spec 011's `tlsPort` contract).

### Resource

A managed dependency (postgres, redis, rabbitmq, …). It has two distinct blocks: `env` is the container's runtime configuration (just like an Application's `env`, plus `generated` secrets); `outputs` is a pure export allowlist of what other manifests may read via `valueFrom`.

```yaml
apiVersion: shrine/v1
kind: Resource
metadata:
  name: hello-db
  owner: team-a
  access:
    - team-b          # teams allowed to consume this resource
spec:
  type: postgres
  version: "16"
  image: postgres:16  # optional, defaults to type:version
  port: 5432
  env:                # runtime configuration → the container's environment
    - name: POSTGRES_DB
      value: hello
    - name: POSTGRES_PASSWORD
      generated: true # random secret, persisted across redeploys via SecretStore
  outputs:            # export allowlist → what consumers may read (name + optional template)
    - name: POSTGRES_DB   # re-export an env var by name
    - name: host          # built-in → team-a.hello-db (container DNS name)
    - name: url
      template: "postgres://postgres:{{.POSTGRES_PASSWORD}}@{{.host}}:{{.port}}/{{.POSTGRES_DB}}"
  networking:
    exposeToPlatform: false
  volumes:
    - name: data
      mountPath: /var/lib/postgresql/data
```

- **`env`** entries set exactly one of `value` (literal), `valueFrom` (`vault:…`, or another manifest's exported output), `template` (Go `text/template` over sibling env + `{{.team}}`/`{{.name}}`), or `generated` (random secret). Reserved names `host`/`port`/`team`/`name` are not allowed.
- **`outputs`** entries set only a `name` and an optional `template`. A bare `name` re-exports a declared env var or the built-in `host`/`port`. A `template` may reference any declared env var (exported or not) plus `{{.host}}`/`{{.port}}`/`{{.team}}`/`{{.name}}`. Setting `value`/`valueFrom`/`generated` on an output is rejected (declare it under `env` instead).
- **`command`** works as on an Application: an optional list that replaces the image's default command, entrypoint kept.
- **Strict allowlist:** consumers may reference only keys present in `outputs`. An env var that is not exported is private to the resource. Resources are first-class consumers too — a resource's `env` `valueFrom` may reference other manifests' exported outputs.

### Team

Registers a team space and sets quotas.

```yaml
apiVersion: shrine/v1
kind: Team
metadata:
  name: team-a
spec:
  displayName: "Team Alpha"
  contact: alice@example.com
  quotas:
    maxApps: 3
    maxResources: 5
    allowedResourceTypes:
      - postgres
      - rabbitmq
    allowDockerSocket: false   # optional; true lets workloads set dockerSocket: readOnly
```

## Project Structure

```
shrine/
├── cmd/                        # Cobra commands (thin dispatchers)
│   ├── root.go                 # Global flags: --config-dir, --state-dir
│   ├── deploy.go               # shrine deploy [--path] [--dry-run] + `team <name>` subcommand
│   ├── bump.go                 # shrine bump application|resource <name> [-v] [--dry-run]
│   ├── teardown.go             # shrine teardown <team>
│   ├── delete.go               # shrine delete team|application|resource <name> [--team] [--dry-run]
│   ├── generate.go             # shrine generate team|app|resource <name>
│   └── ...
├── internal/
│   ├── manifest/               # YAML structs, parser, validator, template helpers
│   │   ├── types.go            # ApplicationManifest, ResourceManifest, TeamManifest
│   │   ├── parser.go           # two-pass YAML loader (probe kind → unmarshal)
│   │   ├── validate.go         # multi-error structural validation
│   │   └── template.go         # ExtractFieldRefs: walks text/template parse trees
│   ├── topo/                   # Standalone Kahn's algorithm (shared by planner + resolver)
│   │   └── topo.go             # Sort(deps map[string]map[string]struct{}) ([]string, error)
│   ├── planner/                # Dependency graph, access checks, ordering
│   │   ├── loader.go           # LoadDir → ManifestSet (duplicate detection, recursive scan)
│   │   ├── resolve.go          # validateDependencies, access checks, quota enforcement
│   │   ├── templates.go        # Plan-time template ref validation (unknown refs rejected)
│   │   ├── enrich.go           # Enricher chain + helpers — infers same-team valueFrom edges; fail-fast on cross-team. See specs/020-infer-valuefrom-deps/spec.md
│   │   ├── enrich_valuefrom.go # Production rules for valueFrom: resource.*/application.* refs (see specs/020-infer-valuefrom-deps/quickstart.md)
│   │   ├── order.go            # Topo sort over Resource+Application graph → []PlannedStep
│   │   └── plan.go             # Plan(): the single deploy-planning entry point over a pre-loaded ManifestSet — resolve → enrich → collision checks → order (or one step when filtered to an app/resource). PlanTeardown(): steps from recorded deployments
│   ├── resolver/               # Materializes outputs and env at deploy time
│   │   ├── resolver.go         # LiveResolver: secrets, templates, valueFrom lookup
│   │   └── dry_run_resolver.go # DryRunResolver: same API, placeholder values
│   ├── engine/                 # Orchestrator: dispatches PlannedSteps to backends
│   │   ├── engine.go           # ExecuteDeploy, ExecuteTeardown
│   │   ├── backends.go         # ContainerBackend, RoutingBackend, DNSBackend interfaces
│   │   ├── dryrun/             # Print-only implementations of all three backends
│   │   └── local/              # Real Docker backend
│   │       └── dockercontainer/
│   ├── config/                 # Path resolution (Flag > Env > XDG/FHS) + config.yml loader
│   ├── handler/                # Business logic handlers called by cmd/ (teams, deploy, etc.)
│   │   └── apply.go
│   └── state/                  # Store interfaces + local filesystem implementations
│       └── local/              # SubnetStore, SecretStore, DeploymentStore
├── specs/                      # Provider-agnostic specs (source of truth)
│   ├── README.md               # How to use the spec system with any AI
│   ├── progress.md             # Phase checklist, decisions, known gaps
│   └── features/               # One file per feature
│       ├── routing.md          # Phase 9: Traefik route generation + SSH push
│       ├── logging-observer.md # Decoupled event stream for CLI output
│       └── integration-tests.md# Integration test suite architecture + phases
├── agents/                     # Thin AI consumer adapters
│   └── claude.md               # Claude persona + session kickstart
└── tests/
    └── smock/                  # Integration fixture: aterrizar + backendredis + externaldeps
```

## Networking Model

- Every team gets a private bridge network: `shrine.<team>.private` with an auto-assigned `/24` from `10.100.0.0/16`
- A single shared platform network (`shrine.platform`, `10.200.0.0/24`) exists for cross-team communication
- `networking.exposeToPlatform: true` attaches a container to **both** its team network and `shrine.platform`
- Cross-team dependencies require the producer to set `exposeToPlatform: true` (reachability) **and** list the consuming team in `access:` (authorization) — two separate checks at plan time
- `shrine.platform` is never torn down by `shrine teardown` — it is global, not team-owned
- External access is via Traefik by default. Traefik reaches containers by DNS name over the Docker bridge network
- `networking.publish` additionally binds an Application's `spec.port` to the host loopback (`127.0.0.1:<port>`) — `publish: true` auto-allocates from 30000–32767 (stable across redeploys, persisted in `hostports.txt`), `publish: {hostPort: N}` claims an explicit port (1024–65535 excluding the auto range; conflicts fail dry-run and deploy). Publish implies platform-network attachment but grants no cross-team access and no Traefik routing

## Deploy Pipeline

```
shrine deploy
     │
     ├── planner.LoadDir()           → ManifestSet (all Applications + Resources, recursive)
     ├── planner.Plan()              → the single planning entry point
     │     ├── Resolve()             → validates deps, access, quotas, template refs
     │     ├── ChainEnrich()         → infers deploy-order edges from same-team valueFrom refs; fail-fast on cross-team or absent target unless an explicit spec.dependencies entry covers it
     │     ├── Detect*Collisions()   → host-port and routing collision checks
     │     └── Order()               → topo-sorted []PlannedStep (Kahn's algorithm)
     ├── engine.ExecuteDeploy(steps, set)
     │     ├── Container.ResolveImage(op)   ← pre-pass over every planned step, in step order: expand alias, pull per policy, learn the registry digest and local image id
     │     ├── Container.CreatePlatformNetwork()
     │     ├── Resolver.ResolveResource()  ← pre-pass over every Resource in the set, in resource-dependency order
     │     ├── for each step (topo order):
     │     │     ├── Resolver.ResolveApplication()   ← Application steps only: env from static values + valueFrom
     │     │     ├── Container.CreateNetwork(team)
     │     │     ├── Container.CreateContainer(op)   ← uses the pre-resolved image; reconcile-by-name, multi-network attach
     │     │     ├── Routing.WriteRoute(op)           ← Traefik dynamic config via SSH
     │     │     └── DNS.WriteRecord(op)              ← AdGuard API call
     │     └── Routing.Finalize()
     └── done
```

**Image resolution runs first and fails with zero changes.** `ResolveImage` is called for every planned step before `CreatePlatformNetwork`, so an unresolvable reference stops the deploy before any network or container exists; the result (`Ref`, `Digest`, `ImageID`) rides on `CreateContainerOp`, and `CreateContainer` resolves on its own only when `ImageID` is empty, which is the Traefik plugin's direct path. See `specs/032-preflight-image-resolve/`. Under `imagePullPolicy: Pinned` the pre-pass reuses the exact version recorded in `pins.txt` (pulling it by digest only when the host lacks it) or, on the first deploy, pulls the newest version and records its digest; a resolution under `Always` or `IfNotPresent` releases any pin, so returning to `Pinned` is a first deploy again. See `specs/033-pinned-image-policy/`. A `shrine bump` records a new pin through the same `ResolveImage` (`Repin` set, source `repinned`) without touching any container; a pinned exact version the registry no longer serves fails the pre-pass with a message naming the bump to run. See `specs/036-bump-command/`.

**The resolver is an engine collaborator, not a pipeline stage.** The handler never calls it; `Engine` holds a `resolver.Resolver` and invokes it at two points inside `ExecuteDeploy`:

1. `ResolveResource` — a pre-pass over every Resource in the manifest set (not just the planned steps), before any container is created. Each call returns `ResolvedResource{Env, Exports}`: `Env` feeds that resource's container; `Exports` (the `spec.outputs` allowlist) is collected into `ResolvedDependencies` for consumers. Resources resolve in dependency order so one can read another's exports.
2. `ResolveApplication` — once per Application step inside `deployApplication`, resolving its env against the `ResolvedDependencies` built by the pre-pass.

`--dry-run` swaps all three backends for print-only implementations and the resolver for `DryRunResolver`, wired at startup. No special-casing in the engine.

**Doc/code drift policy.** This file is the brief humans and AI sessions navigate the code from. A change that moves a seam — who calls whom across the packages above, or the order of the stages in this diagram — must update `AGENTS.md` in the same PR.

## Key Design Decisions

**Env/output split (SRP).** A Resource's `env` is its runtime configuration; its `outputs` is a pure export allowlist (name + optional template, no values). The planner validates `valueFrom` references against the exported output names (strict allowlist) — an un-exported env var is private. No type-specific knowledge in the resolver; any resource type works without code changes.

**No `url` built-in.** Applications expose `host` and `port` only. Scheme composition (`http://`, `grpc://`, `ws://`) is the consumer's job via `template` env entries. Avoids baking HTTP assumptions into the engine.

**Level-triggered reconciliation.** `deployed.txt` is a belief cache; Docker is the source of truth. Every operation inspects real container state by name (`<team>.<name>`) before acting. "Not found" during teardown is a soft success.

**Pluggable backends.** `Engine` holds three optional interfaces (`ContainerBackend`, `RoutingBackend`, `DNSBackend`). Nil backends are skipped silently. Dry-run is just a different set of implementations wired in at startup.

**Topological ordering.** Resources and Applications form a DAG. Kahn's algorithm in `internal/topo/` is shared by the planner (deploy ordering) and the resolver (template resolution within a resource). Cycles are detected and rejected at plan time.

## State Directory Layout

```
<state-dir>/                     # default: ~/.local/share/shrine/
├── subnets.txt                  # allocated /24 subnets (one per team)
├── <team>/
│   ├── secrets.env              # generated secrets (KEY=VALUE, 0600)
│   ├── deployments.txt          # deployed resource records (<kind> <name> <container-id> <config-hash> <image> <pull-policy>; `-` for an empty value)
│   └── pins.txt                 # image pins (<kind> <name> <requested> <pinned> <pinned-at>); survive teardown, released by delete and by a manifest-owned deploy; replaced by `shrine bump`
└── teams/                       # synced Team manifests (JSON)
```

## Config Directory Layout

```
<config-dir>/                    # default: ~/.config/shrine/
└── config.yml                   # registry credentials, specsDir, gateway IP, image pull policy default
```

```yaml
specsDir: ~/projects/myapp/manifests   # default specs directory (~ is expanded)
imagePullPolicy: Pinned                 # optional default pull policy for manifests that name none: Always | IfNotPresent | Pinned; absent = derived rule
registries:
  - host: ghcr.io
    username: myuser
    password: mytoken
plugins:
  gateway:
    traefik:                          # presence + at least one non-zero field activates the plugin
      image: traefik:v3.7.0-rc.2      # optional, default v3.7.0-rc.2
      routing-dir: /var/lib/shrine/traefik   # optional, default {specsDir}/traefik/
      port: 80                         # optional HTTP entrypoint, default 80
      tlsPort: 443                    # optional HTTPS host port; publishes <tlsPort>:443/tcp and adds websecure entrypoint
      dashboard:                       # optional; when present, port + credentials are required
        port: 8080
        username: admin
        password: s3cr3t
```

## Plugins

### Gateway: Traefik (`internal/plugins/gateway/traefik/`)

Self-contained gateway plugin. Activates when `plugins.gateway.traefik` is present and has at least one non-zero field. When active:

- writes `traefik.yml` (static config) to the resolved routing-dir
- registers a `RoutingBackend` that writes `dynamic/{team}-{name}.yml` per app with both `routing.domain` and `networking.exposeToPlatform: true`
- starts the `platform.traefik` container on `shrine.platform` with `RestartPolicy: always`, the routing-dir bind-mounted to `/etc/traefik`, and host port bindings for the entry point (and dashboard, if enabled)
- writes each generated file once and never rewrites or removes it afterwards: `traefik.yml` and `dynamic/{team}-{name}.yml` are left untouched once they exist, and teardown warns about leftover route files rather than deleting them; operator-added files in routing-dir are never touched. See [specs/009-preserve-app-configs/spec.md](specs/009-preserve-app-configs/spec.md#generated-gateway-file-lifecycle-canonical)

`shrine deploy --dry-run` validates plugin config (failing fast on missing dashboard credentials) but writes no files and starts no container; route operations are emitted as `[ROUTE]` log lines via the dry-run routing backend.

`engine.CreateContainerOp` was extended with three optional fields used by the plugin: `RestartPolicy`, `BindMounts`, and `PortBindings`. Default container behavior is unchanged when these are zero values.

## Testing

```bash
go test ./...                        # run all tests
go test ./internal/planner/...       # single package
go run . deploy --path tests/smock/ --dry-run  # integration smoke test (no Docker needed)
go run . deploy --path tests/smock/          # real Docker round-trip
go run . teardown backend
go run . teardown external
```

The `tests/smock/` fixture is the integration gate: three manifests across two teams (`backend`, `external`) with cross-team app→app and app→resource dependencies.

### Integration tests (`tests/integration/`, build tag `integration`)

- **Never run the full integration suite locally.** It drives real Docker and is too heavy for a dev machine. Run only the test you are working on: `go test -tags integration ./tests/integration/ -run '^TestName$/subtest' -count=1`. Group a story's tests under one top-level `TestXxx` so a single `-run` pattern selects them.
- **Tests read as recipes.** A reader who doesn't know Go should follow each step as plain instructions. Use the `testutils` helpers instead of raw calls:
  - `tc.Deploy(dir)` instead of `tc.Run("deploy", "--path", dir, "--state-dir", tc.StateDir)`.
  - `tc.CopyManifest(fixture)` with `.Set("spec.field", value)` / `.Remove("spec.field")` to edit a manifest between deploys, instead of hand-written YAML strings.
  - `tc.WatchContainer(name)` with `.AssertRecreated()` / `.AssertNotRecreated()` to check whether a deploy replaced a container.
  - Name containers with constants and keep one short comment per step when the intent isn't obvious.

## Documentation site

Official docs are published at <https://carlosh-plata.github.io/shrine/>. **Every documentation page exposes a sibling raw-Markdown URL** at `<page>/index.md` — append `index.md` to any docs URL to get the verbatim source as `text/markdown`, no site chrome. Use this to ingest pages directly:

```text
https://carlosh-plata.github.io/shrine/cli/apply/index.md
https://carlosh-plata.github.io/shrine/guides/traefik/index.md
```

The CLI reference is auto-generated from this repo's Cobra tree by an auxiliary tool at `docs/tools/docsgen/` (separate Go module — does not pollute the main `go.mod`). To regenerate locally:

```bash
make docs-gen-cli
make docs-serve   # preview at http://localhost:1313/shrine/
```

Source content lives under `docs/content/`. Contributing workflow: `docs/content/getting-started/contributing-to-docs.md`.
