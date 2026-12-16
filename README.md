# Nuxt Threeport Module

A [Threeport](https://threeport.io) module that manages Nuxt.js application
deployments.

Like every Threeport module, this is a Go project. Nuxt is the workload the
module deploys, not the language it is written in: the controller reconciles
`NuxtDefinition` and `NuxtInstance` objects by generating Kubernetes manifests
and handing them to the Threeport API as a Kubernetes workload. The module
targets Nuxt's Node/Nitro server mode (`node .output/server/index.mjs`
listening on port 3000) — the same shape `nuxt build` produces whether the
app runs with SSR on or off, since even SPA mode (`ssr: false`) still ships a
Nitro server rather than static output.

## Objects

**`NuxtDefinition`** describes how a Nuxt application is built and
configured. It is the reusable part: one definition can back many instances.

| Field | Required | Notes |
|---|---|---|
| `Image` | yes | The application's container image. A Nuxt project has no canonical public image — every project builds its own — so the module cannot deploy anything without it. |
| `EnvVars` | no | Arbitrary environment variables passed through to the container as plain (non-secret) values. Generic on purpose: unlike Django, Nuxt has no single framework-mandated setting, just whatever the app's own server or `nuxt.config.ts` reads from `process.env`. `NITRO_HOST`, `NITRO_PORT`, and `NODE_ENV` are set by the module itself and rejected if a config tries to set them. |
| `Environment` | no | Drives the default replica count. Defaults to `dev`. |
| `Replicas` | no | Overrides the replica count derived from `Environment`. |

**`NuxtInstance`** is a running deployment of a definition.

| Field | Required | Notes |
|---|---|---|
| `SubDomain` | no | The subdomain used to reach this instance when a domain name is attached. Not yet acted on — see limitations. |
| `SecretEnvVars` | no | Sensitive environment variables (a gateway CA certificate, a session signing key) delivered via a Kubernetes Secret in this instance's own namespace, instead of as plain container env. Encrypted at rest using Threeport core's own `encrypt:"true"` field mechanism. On the instance rather than the definition because these commonly differ per deployment target — see limitations for what that means for `tptctl nuxt get`. |
| `KubernetesRuntimeInstanceID` | no | The runtime to deploy to. Falls back to the control plane's default runtime when unset. |
| `NuxtDefinitionID` | yes | The definition this instance deploys. |

## Status

What works today, updated as the module progresses.

| Piece | State |
|---|---|
| SDK config and API objects | done |
| Generated API server, client, controller scaffolding | done |
| Kubernetes manifests for the Nuxt app | done |
| Definition reconciler | done |
| Instance reconciler | done |
| Config abstractions (`pkg/config`) | done — see `samples/` |
| tptctl plugin | builds, installs, and serves its subcommands |
| Verified against a live control plane | yes — see below |
| Demo application and deploy example | `examples/` |

## What has been verified

The module was installed into a Threeport control plane on kind (auth
enabled, tracking the `0.7` branch tip) and exercised end to end with the
`examples/nuxt-demo` image:

- `tptctl nuxt create nuxt -c samples/nuxt.yaml` created a `NuxtDefinition`
  and `NuxtInstance` together and both reconciled without a requeue
- the workload deployed exactly two resources: a Deployment and a Service —
  no database, no PVC, no migration job, matching the design
- the pod reached `Running`/`1/1 Ready` on the first attempt, which is the
  `httpGet /` readiness probe passing against the real Nitro server rather
  than just an open TCP socket
- `EnvVars` from the sample config (`NUXT_PUBLIC_APP_NAME`) reached the
  container alongside the module's own fixed `NITRO_HOST`/`NITRO_PORT`/
  `NODE_ENV`, confirmed with `kubectl exec ... -- env`
- the app was reachable through the Service on port 3000 and rendered the
  expected page
- deleting the defined instance removed the workload and its namespace
  entirely (confirmed no `nuxt-demo-*` namespace remained)
- recreating immediately after deletion succeeded cleanly and reached
  `Running` again, with a freshly assigned namespace

**The module was separately used to deploy the real `qleet-portal`
application onto an already-running control plane** (`local-0`, which also
hosts `qleet-threeport-module` and a nested customer control plane) rather
than a fresh test cluster — proving the module coexists cleanly alongside
other modules rather than needing a control plane of its own:

- `EnvVars` carried the real (non-sensitive) gateway hostname/port/dial
  address, and `SecretEnvVars` carried the gateway's CA certificate and a
  session signing key, both confirmed present in the running container via
  `kubectl exec ... -- env`
- with those wired up, the portal completed a real TLS handshake against
  the actual APISIX gateway - which required matching the SNI hostname to
  the one on the gateway's real server certificate, not the raw Kubernetes
  Service DNS name the module's own `DIAL_ADDR` uses to actually reach it
- the request then reached the real `qleet-threeport-module` rest-api and
  got back a genuine validated JSON error (a `400` with a real field
  validation message), not a connectivity failure - proving a full
  request/response round trip through the deployed application, the
  Secret-delivered credentials, and the gateway

Two real bugs surfaced during this and are now fixed:

**`NuxtDefinitionConfig.Delete` returned before the definition was actually
gone.** Unlike `NuxtInstanceConfig.Delete`, it had no wait-for-removal loop,
so a `delete` immediately followed by a `create` of the same name could hit
"Object conflicts with an existing object on: Name" - the row was still
present while the reconciler's async cleanup finished. It now polls until
not-found first, the same as the instance config already did.

**A `threeport-sdk gen`-generated migration only ever creates missing
tables - it never alters an existing one.** Adding `SecretEnvVars` to
`NuxtInstance` needed a hand-written follow-up migration, since `000001`'s
`createMissingTables` is a no-op against a table that already exists (see
"Development" below for the pattern this led to).

One thing came out of standing up a *test* control plane for this,
unrelated to this module's own code:

**A `kind` control plane brought up with `--auth-enabled=false` never
becomes reachable on the public `v0.7.0-rc.0` component images.** Every
core controller's `WaitForAPI` dials the API server on port 443 only and
gives up after 60 retries, because the published image predates a fix (now
on the `0.7` branch tip, not yet released) that also tries port 80 — the
port the API Service actually listens on when TLS is off. Every controller
crash-loops on `Readiness probe failed` indefinitely as a result, and the
control plane never comes up far enough to install anything into. Bringing
the control plane up with auth enabled (the default) works correctly, since
the controllers then correctly find the API on the port it is really
serving. This module's own controller carries no such assumption — it was
only encountered getting the *core* control plane running for this test —
but it is worth knowing before trying `--auth-enabled=false` against these
published images.

## Known limitations

**No database story.** Nuxt applications commonly have none — the workload
is stateless by default — so unlike Django's module this one does not model
a database at all. An app that needs one (Redis for session storage, for
example, the way `qleet-portal` uses it) configures it itself through
`EnvVars` and connects to infrastructure the module does not provision.

**`EnvVars` (definition) stay plain by design; `SecretEnvVars` (instance) is
the encrypted path.** `EnvVars` render directly into the Deployment's `env`
list — fine for values that aren't sensitive. Anything that is (a gateway CA
certificate, a session signing key) belongs in `SecretEnvVars` instead: it's
encrypted at rest via Threeport core's `encrypt:"true"` mechanism, and the
instance reconciler decrypts it and writes it into a Kubernetes Secret
(`<definition-name>-secret-env`) in the instance's own namespace, referenced
from the manifest via a mandatory (not `optional: true`) `envFrom`. A pod
created before that Secret exists sits in `CreateContainerConfigError` and
starts automatically once the reconciler creates it — the same behavior
Django's per-instance secrets rely on.

`tptctl nuxt get` never shows `SecretEnvVars` back, even right after a
`create`/`replace` that just set it (the values in the config file you wrote
are the only place you'll see them again) — the API stores it encrypted and
only the instance reconciler, not `tptctl`, holds the key to decrypt it.
Threeport core's CLI config layer *can* decrypt some encrypted fields on
`get` (see `AwsProviderConfig.Get`), by threading the control plane's
encryption key through from `tptctl`'s own config file, but that means
changing every `Get` method's signature across the generated CLI command
chain — out of scope for wiring this feature up. Worth doing later if the
write-only behavior turns out to matter in practice.

**A replace updates the API object but not the running workload.** Both
update reconcilers are unimplemented stubs, so `tptctl nuxt replace
nuxt-definition` changes the stored definition and reports success while the
deployment goes on running what the previous definition rendered. Until the
update reconcilers are written, changing a deployed application means
deleting and recreating it.

**`SubDomain` is stored but not acted on.** Reaching an instance by
subdomain needs Threeport core's own generic ingress objects -
`GatewayDefinition`/`GatewayInstance`, and for a real DNS record,
`DomainNameDefinition`/`DomainNameInstance` - which the instance reconciler
would create pointing at the app's `KubernetesWorkloadInstance` once it
reconciles. This is deliberately not implemented as anything qleet-specific:
qleet's own module bypasses this core mechanism entirely and hand-rolls its
own APISIX gateway, which is the right call for a SaaS product's gateway but
not something a generic module should depend on.

The core mechanism has a real limitation of its own on a bare `kind`
cluster, though, worth knowing before building against it: Threeport
configures external-dns with a no-op DNS provider on Kind, and
cert-manager's ACME solver is hard-coded to Route53, so a `kind`-hosted
instance could at best get a plain-HTTP gateway installed - not real
DNS/TLS. Even then, the underlying Gloo Edge proxy Service is `type:
LoadBalancer`, which sits `<pending>` forever on `kind` without separately
installed local LB tooling (MetalLB, `cloud-provider-kind`) that Threeport
does not set up automatically. `kubectl port-forward` remains the only way
to reach a `kind`-hosted instance either way, gateway or not.

**Reserved env var names are silently dropped, not rejected, at reconcile
time.** `NITRO_HOST`, `NITRO_PORT`, and `NODE_ENV` in `EnvVars` or
`SecretEnvVars` never reach the container — the config layer's `Validate()`
rejects them up front on `create`/`replace`, so this only matters for an
object edited directly through the API rather than through `tptctl`.

**A `SecretEnvVars` update never reaches a running instance.** `ensureSecret`
creates the Kubernetes Secret once and never overwrites it — the same
"replace doesn't touch the running workload" limitation above, applied to
this Secret specifically. Changing a deployed instance's secret values means
deleting and recreating it.

## Threeport version

This module tracks the tip of the Threeport `0.7` branch rather than a
release, the same as `django-threeport-module`. Pin this to a release once
the `0.7` line has one.

## Trying it out

`examples/nuxt-demo` is a minimal Nuxt 3 application built for this: it
renders a static page with a timestamp, so a successful response proves the
container started and Nitro is serving. Its `Dockerfile` mirrors
`qleet-portal`'s own build exactly (`node:20-alpine` → `npm ci` → `nuxt
build` → copy `.output/` into a slim runtime image, `CMD ["node",
".output/server/index.mjs"]`), so this demo proves the module against the
real deployment shape `qleet-portal` will eventually use.

### 1. Build and publish the demo image

The dev flow pulls from the local registry that `mage dev:localRegistryUp`
starts on port 5001, not from `ImageNamespace`.

```bash
cd examples/nuxt-demo
docker build -t localhost:5001/nuxt-demo:v0.1.0 .
docker push localhost:5001/nuxt-demo:v0.1.0
```

### 2. Build and install the module

```bash
mage build:allImagesDev     # api, database migrator, controller
mage install:plugin         # puts the tptctl plugin in ~/.threeport/plugins
tptctl nuxt install -r localhost:5001
```

`-r localhost:5001` matters: the install defaults to `ImageNamespace`, and
the dev images are in the local registry.

### 3. Deploy an application

```bash
tptctl nuxt create nuxt -c samples/nuxt.yaml
```

`samples/nuxt.yaml` creates a definition and an instance that share a name -
a defined instance. `samples/nuxt-definition.yaml` and
`samples/nuxt-instance.yaml` create either half on its own, which is what to
use for several instances of one definition.

A config file is read strictly: a field the values objects do not carry is
an error rather than something quietly ignored. `Image` is required, `Name`
and `Environment` have to be usable as Kubernetes label values, `Replicas`
cannot be negative, and `EnvVars` keys must be valid environment variable
names that are not reserved — all of it reported before anything is sent to
the API.

A replace keeps an instance on the runtime it is already on. Omitting
`KubernetesRuntimeInstance` means "the default" on a create and "leave it
where it is" on a replace, so editing an unrelated field in a config that
does not name a runtime cannot move a running workload to another cluster.
Naming a different one is reported rather than performed.

Watch it arrive. Threeport assigns a namespace per workload instance, so
find it rather than assuming `default`:

```bash
NS=$(kubectl get ns -o name | grep nuxt-demo- | sed 's|namespace/||')
kubectl -n $NS get pods
```

Expect one pod, running. Then reach the application:

```bash
kubectl -n $NS port-forward svc/nuxt-demo 3000:3000
curl localhost:3000
```

### 4. Clean up

```bash
tptctl nuxt delete nuxt -c samples/nuxt.yaml
```

Deletion is asynchronous: the API marks the instance and the reconciler
tears the workload down before the row goes away. `NuxtInstanceConfig.Delete`
waits for that, so removing a defined instance no longer fails on the
definition still having instances attached.

## Releasing

Pushing a version tag to `main` publishes the images to `ghcr.io/threeport` and
creates a GitHub release. See [docs/release.md](docs/release.md).

## Development

```bash
threeport-sdk gen --config sdk-config.yaml   # regenerate after changing pkg/api
go build ./...
mage build:plugin                            # build the tptctl plugin
```

**Keep the SDK version in step with `go.mod`.** The generated installer and
reconcilers call into `github.com/threeport/threeport`, so run `threeport-sdk`
at the same version as that module's pin in `go.mod` (build it from
`github.com/threeport/threeport/cmd/sdk@<version>`), then `go mod tidy`.

**Install target.** `tptctl nuxt install` installs into the control plane the
current `tptctl` context points at. The installer asks that control plane for
its namespace and copies its secrets from there, rather than assuming the
default `threeport-control-plane` namespace. There is no
`--control-plane-namespace` flag: make the target control plane current before
installing.

**Installing on a child control plane.** Point `tptctl` at the parent control
plane and name the child with `--control-plane-name`:

```bash
tptctl nuxt install --control-plane-name <child-name>
```

The command records the install on the child through the parent and returns
with "module install started"; the child's control plane runs the install
itself. Without `--control-plane-name` the module installs directly on the
control plane `tptctl` is pointed at, as above.

`--image-pull-secret-file` can't be combined with `--control-plane-name`: the
child's install job doesn't receive the credentials file, so the command
rejects the combination instead of starting an install that can't pull images.
Install on a child from a private registry by pointing `tptctl` at the child
directly.

`--module-namespace` installs the module into a namespace other than the
default `threeport-nuxt`. The control plane's install job passes it when a
module isn't in its default namespace, so the plugin must accept it.

`cmd/nuxt/cmd/install.go` is scaffolding that `threeport-sdk gen` writes once
and never updates. After bumping the SDK pin, delete it and regenerate to pick
up changes to the install command. This is interim: once
[threeport/threeport#891](https://github.com/threeport/threeport/issues/891)
lands the command becomes boilerplate and the scaffold goes away
([#12](https://github.com/threeport/nuxt-threeport-module/issues/12)).

**Adding a field to an existing API object needs a hand-written migration.**
`threeport-sdk gen` only regenerates `cmd/database-migrator/migrations/000001_init.go`
if it doesn't already exist, and that migration's `createMissingTables` skips
any table that's already there - it never adds columns to one. Once a module
has been installed anywhere, a new field needs its own numbered migration
(`000002_add_secret_env_vars.go` is the template to copy). Prefer
`gormDb.Migrator().HasColumn(...)`/`AddColumn(...)` scoped to the one new
field over `gormDb.AutoMigrate(...)`: `AutoMigrate` also reconciles every
index and constraint on the table, and hit a CockroachDB constraint-naming
mismatch against an already-existing table the one time this was tried for
real. `cmd/database-migrator/schema_drift_gen_test.go` catches a missing
migration for a *new* table, but only a real install against CockroachDB
catches this class of bug on an *existing* one - the test's sqlite backend
doesn't reproduce the constraint-naming mismatch.
