# Running on the hub

This guide takes a compose project to its first sealed run on the hub. The [usage guide](guide.md) covers writing suites and running the runner against a stack you start yourself; everything there about suites, `ctx` and the helpers applies here too. The run rules themselves are in [harness](harness.md), [sealing](sealing.md), [lifecycle](lifecycle.md) and [verdict](verdict.md); this page says what a consumer writes and why.

A sealed run is one commit and one suite on a fresh environment: the hub copies the commit out of git, generates credentials inside the run, starts the stack on internal networks with no route out, runs the suite in a container on those networks, and reads the verdict from the runner's result file. Uncommitted changes are never part of a run.

## Steps

1. Start a hub and allow the repository.
2. Write `.cockpit/project.yaml`.
3. Generate the run's credentials with `env.command`.
4. Replace every external service with a fake on the stack.
5. Give each expected service a readiness signal.
6. Write a suite, and optionally collectors.
7. Commit, then `cockpit runs submit --wait`.
8. Optionally, record what each service was asked and what it answered.

## 1. Start a hub

The hub keeps its state in `COCKPIT_HOME` (default `~/.local/state/cockpit`) and listens on `127.0.0.1:7710` (`COCKPIT_PORT`). It runs only commits of the repositories listed in `<COCKPIT_HOME>/config.yaml`:

```yaml
allowedRepositories:
  - /Users/me/src/shop
```

The path is compared after resolving links, against the repository's git common directory, so worktrees of a listed repository pass. A submodule checkout is a repository of its own (its common directory is under the umbrella's `.git/modules/`), so list and submit the umbrella. On macOS `/tmp` is `/private/tmp`; either spelling works because both resolve the same way. The same file holds the hub limits; the keys and defaults are in [harness](harness.md#allowed-repositories). Then:

```sh
cockpit hub
```

The screen is at `http://127.0.0.1:7710`. `cockpit runs` reads the hub address from `COCKPIT_URL` (default `http://127.0.0.1:7710`), not from `COCKPIT_PORT`.

### A second hub on the same host

Each hub leases its own port block, and the defaults are the same for every hub, so a second hub needs all of these:

| Setting | Why |
| --- | --- |
| `COCKPIT_HOME` | its own state directory |
| `COCKPIT_PORT` | its own listen port; set `COCKPIT_URL` to match for `cockpit runs` |
| `ports.base` in its `config.yaml` | a block that does not overlap the other hub's (`base` to `base + slots * 100`) |
| `reservedPorts` in its `config.yaml` | the other hub's block, so this hub never leases into it |

Hubs register in a shared registry (`~/.local/state/cockpit-hubs`, moved with `COCKPIT_REGISTRY`) so each screen shows the others and knows whose environments it sees. A hub with its own registry works, but it lists the other hub's environments as orphans. The running cap counts every running compose project on the host that is not this hub's, so another hub's kept environments use up this hub's cap.

## 2. The project declaration

The hub reads `.cockpit/project.yaml` from the submitted commit, unless the run names [another declaration](#more-than-one-declaration). `schema/declaration.json` describes every field; this is a complete declaration for a project with an API, a worker, a PostgreSQL database and a fake for an external service:

```yaml
hostApi: 1
project:
  expectedServices: [db, api, worker, rates]
compose:
  files: [compose.yaml, .cockpit/compose.e2e.yaml]
env:
  image: alpine@sha256:<digest>
  command: [sh, .cockpit/gen-env.sh]
  outputs: [.env, e2e.private.env.json]
secrets:
  sources:
    - { path: .env, format: dotenv }
ports:
  - { name: api, offset: 0, service: api, port: 8080, display: Shop API, open: link }
  - { name: db, offset: 1, service: db, port: 5432, display: PostgreSQL, open: copy }
databases:
  - name: shop
    driver: postgres
    port: db
    readSchemas: [public]
    rootSecret: DB_PASSWORD
    rootUser: shop
    database: shop
scripts:
  dir: e2e
  suites: e2e/suites
  collectors: e2e/collectors
telemetry:
  otlp:
    services: [api, worker]
```

For MySQL the database entry differs only in what the names mean: `readSchemas` lists databases, `database` (optional) is the default database for unqualified table names and must be one of them, and `rootUser` defaults to `root`:

```yaml
databases:
  - { name: library, driver: mysql, port: mysql, readSchemas: [library], database: library, rootSecret: MYSQL_ROOT_PASSWORD }
```

Every path is relative to the repository root, and a path may lead into a git submodule: the hub reads the pinned commit of each submodule that a declared path lies in or contains as a directory of the repository, and leaves every other submodule out of the run (see [section 7](#7-submit-and-read-the-result)). The fields an adopter usually gets wrong:

- **`project.expectedServices`** are the services the boot stage waits for. Leave out services that only run under a profile.
- **`compose.files`** is the whole file set, in order. A consumer keeps its own `compose.yaml` and adds an overlay for what only the sealed run needs (fakes, healthchecks, env overrides). Do not add the runner overlay that `cockpit init` writes: the hub generates its own harness, and it removes every published `ports:` entry of the consumer. A declared file may pull in other files with compose `include:`, such as the stacks of submodules that a declared path references. The hub follows them from the commit, a top-level include path resolves against `compose.projectDirectory`, and every include value must stay inside the commit and outside the submodules the run leaves out ([harness](harness.md#compose-includes)).
- **`ports`** publishes a service on the host. Offset `n` is reachable at `127.0.0.1:<base + n>` while the run's environment is up, and its name is how collectors reach it (`ctx.http`, `databases[].port`). Offset 99 is reserved for the seal probe.
- **`databases`** lets collectors read a database through `ctx.sql.query(name, ...)`, where `name` is `databases[].name`. The database must also be published under `ports`. `rootSecret` is a key in a `dotenv` source of `secrets.sources`; the hub logs in as `rootUser` (default `postgres` or `root`) with that value only to create a read-only user for the run, and reads as that user. For PostgreSQL `readSchemas` are schemas inside `database` (default `postgres`), and the reader can select from the tables that exist when the collectors start; name the role that creates later tables in `ownerRole`. For MySQL `readSchemas` are databases.
- **`telemetry.otlp.services`** names the compose services that export OpenTelemetry traces and metrics. The hub then adds the `cockpit-otlp` receiver to the run and sets the standard `OTEL_*` variables in each named service, pointing its exporter at `http://cockpit-otlp:4318` over HTTP with protobuf, with metrics every 2 s, spans batched every 500 ms and parent-based sampling that keeps every request the runner sends ([harness](harness.md#generated-harness) lists the five variables). A service whose OpenTelemetry SDK reads these variables needs nothing else; one that maps only some of them, such as Spring Boot, also sets its own properties in the overlay. Each name must be a service of the compose files, and not the builder. Telemetry never leaves the run's internal networks. The `Calls` pane of each flow and step draws which service called which from these spans ([traced calls](calls.md)).
- **`scripts`**: suites are `<scripts.suites>/<name>.ts`, collectors `<scripts.collectors>/<id>.ts`, and both directories sit inside `scripts.dir`, which is what the runner sees as `/work/scripts`. `env.json` lives at the top of `scripts.dir`. `scripts.env` names another file inside `scripts.dir` for the runner to read as its public env instead, such as `e2e/env.large.json`.

The hub checks the declaration in a fixed order and rejects a submit with the first problem's kind and field; the table is in [harness](harness.md#reading-the-declaration).

### More than one declaration

A repository can keep more declarations beside `.cockpit/project.yaml`, each a complete declaration in `.cockpit/<name>.yaml`, for example one per stack. A run reads `.cockpit/project.yaml` unless it names another with `--declaration .cockpit/<name>.yaml` (`cockpit runs submit`, `cockpit run`), the submit body field `declaration`, or the action input `declaration`. The name is lowercase letters, digits and `-`; any other value, such as an absolute path, a `..` segment or a file outside `.cockpit/`, is refused before a run is created. The run reads the named file from the commit with the same checks, and inside the run it sits where the default does, at `/work/.cockpit/project.yaml`. Declarations may share `scripts.dir`; give each its own `scripts.suites` or suite names, and its own `scripts.env` when its flows need other addresses:

```yaml
scripts:
  dir: e2e
  suites: e2e/suites-large
  env: e2e/env.large.json
```

`cockpit runs get <id>` prints the declaration a run read, `cockpit runs list` names it beside the suite when it is not the default, and the run record and its report bundle keep it. A queued run absorbs a new submission only when the declaration matches too. The screen's submit form always reads `.cockpit/project.yaml`.

## 3. Credentials

Credentials never come from the repository. `env.command` runs once per run, before compose starts, in `env.image` with no network, as the hub's user, with the extracted commit mounted writable at `/src` as the working directory. The image must be pinned by digest (`docker buildx imagetools inspect alpine:3.20` prints it) and must have `/bin/sh`. The command writes each of `env.outputs` under `/src`, and the hub makes them mode 600:

```sh
#!/bin/sh
set -eu
rand() { head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24; }
db=$(rand)
admin=$(rand)
printf 'DB_PASSWORD=%s\nADMIN_TOKEN=%s\n' "$db" "$admin" > .env
printf '{"local":{"adminToken":"%s"}}\n' "$admin" > e2e.private.env.json
```

- `.env` at the compose project directory, when it is an output, is the env file of every compose call, so `${DB_PASSWORD}` in `compose.yaml` resolves to the run's value.
- An output named `e2e.private.env.json` becomes the runner's private env, which flows read as `ctx.priv`.
- Every output and every `secrets.sources` entry feeds the run redactor: their values are masked as `****` everywhere the run leaves text. `secrets.publicNames` lists dotenv keys or JSON field names whose values are not secret (a user name, a region) and stay readable; `secrets.patterns` adds regular expressions to mask.

## 4. External services

By default the long-running services have no route out of the run at runtime: the hub makes every consumer network internal and the seal check proves it. A service that calls an outside API fails inside a sealed run. Point it at a fake on the stack instead, in the overlay:

```yaml
services:
  rates:
    build: ./e2e/fakes/rates
  api:
    environment:
      RATES_URL: http://rates:8080
```

Building is the exception: `compose build` runs with network access, so a Dockerfile may download dependencies. Downloads that do not fit a Dockerfile (vendoring dependencies into the source before the build) can run in the declared `project.builder`, a service that runs in the build stage, alone on the outside network, binding only the run's build copy of the commit; see [sealing](sealing.md).

When a service must call a real outside service at runtime, declare the open network level:

```yaml
network: open
```

The project networks then route out, the hub skips the network probes, and every other seal still holds: host ports only on the edge and only on `127.0.0.1`, no privileges, no binds outside the run, credentials generated inside the run. The report records `network: open` and lists runtime isolation under what the run did not prove ([sealing](sealing.md#network-level)).

## 5. Readiness

The boot stage waits until each expected service runs and, when it has a healthcheck, is healthy. A service without a healthcheck counts as ready as soon as its container starts, so the suite can race the server's start. Give every expected HTTP service a healthcheck, and gate dependents with `depends_on: {condition: service_healthy}`. A one-shot service (a migration) is ready when it exits 0.

## 6. Suite and collectors

The suite is written exactly as in the [usage guide](guide.md#writing-a-suite). `env.json` names the services by their compose names (`"baseUrl": "http://api:8080"`), because the runner joins the run's internal networks. Mark each id a flow creates with `ctx.ref` so the screen can relate rows and log lines to the step that made them ([guide](guide.md#correlation-keys-and-request-records)).

### Collectors

A collector is a script the hub runs while the environment is up, to record what happened inside it: database rows, log lines, queue contents. It never affects the verdict: the report shows each collector as a stage of its own, `ok` or `error`. Each file `<scripts.collectors>/<id>.ts` default-exports `collector({ id, intervalMs?, run })`, and `id` must equal the file name:

```ts
import { collector } from "cockpit:collect";

export default collector({
	id: "orders-db",
	intervalMs: 2000,
	async run(ctx) {
		const orders = await ctx.sql.query("shop", "select id, status from orders order by created_at");
		for (const [id, status] of orders.rows) {
			ctx.signal.event({
				id: `order:${id}`,
				attrs: { table: "orders", "ref.order": String(id), status: String(status) },
				body: JSON.stringify({ id, status }),
			});
		}
	},
});
```

- **When it runs**: first when the environment is ready, alongside the suite, then every `intervalMs` (1000 to 3600000) while the environment is up, and once more when the report is written. Without `intervalMs` it runs only at the report.
- **Revisions**: an event or a metric with an `id` that is emitted again replaces the earlier one on reads, and an unchanged row is not stored twice, so emitting every row, or every series total, on every run is the intended pattern. Add `rev` to order revisions explicitly. A metric series that re-sends its total under one `id` needs no `rev`, because the later record wins a tie; a `rev` that starts again from 1 after a restart loses to the earlier highest one. A metric without an `id` keeps every point. A metric may also carry a `unit`, a `type` and a `histogram`, as [signals](signals.md#metric-bodies) describes.
- **Attributes the screen reads**: `table` groups events into one table per name in the Table view, `status` and `tone` color the row, `label` titles it, and the keys of a JSON `body` become table columns. A `ref.<name>` attribute relates the row to the steps that marked the same id; declare only the ids that identify the row and keep parent ids in the body, as [correlation keys](guide.md#correlation-keys-and-request-records) explains.
- **Ports**: `ctx.sql`, `ctx.http` (GET and HEAD to the declared port names), `ctx.docker` (logs, service states, and `exec` of argv prefixes listed in `exec.allow`) and `ctx.state` for a cursor between runs of the collector. The declarations in `@d0lim/cockpit-sdk` document each one.
- **Where to see it**: the run's Signals screen lists each collector with its state and failure count, and `GET /api/runs/<id>/signals` returns the same under `collectors`. A passed verdict says nothing about collectors.

## 7. Submit and read the result

Commit first: the hub reads only the commit, and it refuses a submit when a path listed in `inputs.dirty` has uncommitted changes.

An umbrella repository whose services live in git submodules runs like any other: the run's `src/` holds the umbrella's files and, under its path, the files of each pinned submodule commit that the declaration references. A declaration references a submodule when one of its paths lies in it or contains it, such as `inputs.dirty: [services]` or `images[].inputs: [services/api]`. Every other submodule stays an empty directory in the run, so a repository can pin a submodule that only another of its declarations uses, and a bind, build context or compose config file that reaches an unreferenced submodule fails the static seal before any build, naming the submodule. An env command that reads one sees an empty directory, so reference every submodule it reads; the env stage warns, naming the left-out submodules, whenever the declaration has an env command. A compose `extends.file` inside an unreferenced submodule refuses the submit as `compose`, naming the submodule.

This is a breaking change for a stack that binds a whole tree, builds with `build: .` from the repository root or binds `${RUN_BUILD}`: such a path reaches every submodule, so the run fails the static seal while the declaration leaves any submodule out, where every submodule used to be read. Name each submodule under a declared path, such as `inputs.dirty: [vendor/extra]`, or narrow the bind or build context to a directory without left-out submodules ([harness](harness.md#git)). Initialize the referenced submodules in the main checkout (`git submodule update --init --recursive`). The hub reads each one from the repository's `.git/modules/<name>` and never fetches, so a referenced submodule initialized only in a linked worktree, or a pinned commit its module does not hold, refuses the submit as `submodule`. Commit first applies inside submodules too: an edit under a declared path inside a submodule, or a submodule under a declared path checked out at a commit the umbrella does not record, refuses the submit as `dirty`.

```sh
cockpit runs submit --wait
```

`submit` sends the repository of the current directory at `HEAD` (or `--commit`), and with one suite in the commit picks it; otherwise name it with `--suite`. `--declaration` picks [another declaration](#more-than-one-declaration). The exit code follows the verdict (`0` passed, `1` failed, `2` error; the full table is in [api](api.md#cli)). Without a hub, for example in a CI job, `cockpit run --project . --out <dir> --archive <file>` runs the same stages once and exits with the same verdict and the same report bundle ([headless path](sealing.md#headless-path-and-the-unseal-check)). Then:

- `cockpit runs report <id>` prints the flows and steps, and the screen at `/runs/<id>` shows the report, each flow's steps with their requests and refs, and the signals.
- `cockpit runs export <id>` writes the run's report bundle to `<id>.tar.gz`, masked again on the way out, for reading away from the hub ([bundle archive](export.md)). `cockpit runs import <file>` takes such an archive back into a hub as a destroyed run, for one made elsewhere such as in GitHub Actions ([importing](export.md#importing)). `cockpit skill write <dir>` writes the skill an agent reads it with ([usage guide](guide.md#reading-a-run-with-an-agent)).
- When the run ends its containers stop, and the environment stays in the kept pool. `cockpit runs resume <id>` brings it back, `cockpit runs exec <id> -- <flow>` reruns one flow against it, and `cockpit runs destroy <id>` removes it. The report bundle stays after a destroy. A cockpit upgrade that changes the harness version keeps the runs of the old hub listed, but refuses to resume them or run exec in them: destroy them and submit again ([Harness version](lifecycle.md#harness-version)).

## 8. Record a run's service calls

A recording run stores, per flow and step, each call that passes the recorder: its query, headers and bodies, masked. It is off unless the commit declares it and the submission asks for it. The rules are in [wire record](wire.md).

Declare one route per service port to record in `.cockpit/project.yaml`:

```yaml
wire:
  routes:
    - { name: api, service: api, port: 8080 }
    - { name: rates, service: rates, port: 8080 }
```

Change each service-to-service address in the compose overlay to read the route's variable. Without `--wire` the variable is unset and the service keeps its direct address:

```yaml
services:
  api:
    environment:
      RATES_URL: http://${COCKPIT_WIRE_RATES:-rates:8080}
```

Requests a flow sends need no edit, because `baseUrl` stays `http://api:8080` and the runner dials the recorder for it. A value a flow hands to a service, such as a callback URL, is an address the service dials, so write it in `env.json` with the same variable:

```json
{ "baseUrl": "http://api:8080", "callbackUrl": "http://${COCKPIT_WIRE_API:-api:8080}/hooks/done" }
```

Commit, then submit with the flag:

```sh
cockpit runs submit --wire --wait
```

Without a hub, `cockpit run --wire` records the same way, and so does the action's `wire` input ([run on GitHub Actions](#run-on-github-actions)).

Read the record on the run's Wire screen at `/runs/<id>/wire` (the `Wire` pane of a flow or a step under Flows), or at `GET /api/runs/<id>/wire`. The screen draws a step or a whole flow as a sequence diagram, a trace or a table, and `Copy as Mermaid` copies the diagram as text. A route with no calls points at an address that was not changed. Each `cockpit runs exec` in the kept environment adds a take of its own.

The screen says how each call is tied to its step. A service that sends `traceparent` and exports its spans through `telemetry.otlp` gets links proven by its spans. Calls from other services are tied by timing or only listed under the step they ran during ([tying a call to a step](wire.md#tying-a-call-to-a-step)).

The record hides the run's known credentials and every value under a key that names a credential. Any other value stays readable, so add a pattern to `secrets.patterns` for a credential the run does not know and no key names ([masking](wire.md#masking)).

## Run on GitHub Actions

The repository root of cockpit is a composite action. It installs a cockpit release, checks the archive against the release's `checksums.txt`, runs `cockpit run` on the checked-out commit, writes the verdict, the steps, the seal with its network level and the reasons to the job summary, uploads the bundle archive as a workflow artifact, and exits with the code of `cockpit run`:

```yaml
on:
  pull_request:
concurrency:
  group: e2e-${{ github.ref }}
  cancel-in-progress: true
jobs:
  e2e:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@<sha>
        with:
          submodules: recursive
      - uses: d0lim/cockpit@v<version>
        with:
          suite: smoke
```

| Input | Default | Meaning |
| --- | --- | --- |
| `version` | the tag the action is used at | the release to install, such as `0.6.0`; required when the action is used at a branch or a SHA |
| `suite` | empty | the suite; may stay empty when the commit declares one |
| `project` | `.` | the repository directory that holds the declaration the run reads |
| `declaration` | empty | `.cockpit/<name>.yaml` passes `--declaration`, so the run reads [that declaration](#more-than-one-declaration); empty reads `.cockpit/project.yaml`. The job summary names the declaration |
| `archive` | `cockpit-run.tar.gz` | where the bundle archive is written, relative to the workspace |
| `artifact-name` | `cockpit-run` | the uploaded artifact; empty skips the upload |
| `cockpit-path` | empty | a cockpit binary to use instead of a release |
| `wire` | `false` | `true` passes `--wire`, so the run keeps its [wire record](#8-record-a-runs-service-calls); the commit must declare `wire.routes` |
| `build-cache` | `true` | `true` restores a cache of image layers before the run, passes `--build-cache` with a directory under `$RUNNER_TEMP` ([build cache](sealing.md#build-cache)) and saves that directory after the run; `false` builds every layer |

The outputs are `verdict` (empty when the run closed before its suite), `exit-code`, `archive` and `build-cache` (`used`, `skipped` or `dropped`, empty when the run stopped before its build). Runners are Linux, where the seal probes reach the canary on the `docker0` bridge ([sealing](sealing.md#probes)), and the builder runs as the runner's user. The submodules the declaration references must be checked out, because the run reads their pinned commits from the checkout. The archive holds the run's frozen signals, so the imported run shows its trace and service logs, and with `wire: true` its wire record. Open the downloaded archive in a hub to read its pages on the screen ([importing](export.md#importing)): pass the artifact zip the web downloads, or the archive inside it, to `cockpit runs import <file>`, or pick it in the Import form of the Runs screen. Or read it with the skill (`cockpit skill write <dir>`), or open it as files ([bundle archive](export.md)).

A job is billed by its minutes, and a run spends most of them building the commit's images and running its suite; installing cockpit and checking the seal take seconds. A hosted runner starts with an empty Docker daemon, so without a cache every run builds every layer again. With `build-cache: true` the action restores the newest Actions cache entry whose key starts with `cockpit-build-<os>-<arch>-` into `$RUNNER_TEMP/cockpit-build-cache`, and the build takes the time of the services whose image changed. The cache holds the layers of each image and not those of the stages before it ([harness](harness.md)), so it stays small enough for a hosted runner's disk, and a service whose source changed builds its earlier stages again. After the run it hashes the `index.json` of each service in that directory and saves the directory under `cockpit-build-<os>-<arch>-<hash>`, so a run that changed no layer saves nothing: the step is skipped when the key equals the one it restored, which also keeps a pull request from copying an unchanged cache of its base branch into its own scope, and an existing key in the same scope is not written again, and a run whose gate dropped the new cache leaves the old one in place. The save step runs only when the directory holds at least one `index.json` and no `.next` directory, so a new cache that the run could not remove after its gate never leaves the machine. Actions caches belong to the repository and its branches, and GitHub removes the entries a repository has not used for a week. The example keeps the minutes bounded: it runs on pull requests rather than every push, `cancel-in-progress` stops the run of a commit that a newer push replaced, and `timeout-minutes` ends a job whose suite hangs instead of letting it run to the six-hour default. A skipped or dropped cache does not fail the job, but it costs the next runs their speed, so the action reports it where a person sees it: a warning annotation on the run, which also shows on the pull request's checks, and a warning note at the end of the job summary, each with the reason the build stage line gives. A skipped cache names the builder that cannot export one; a dropped cache names the layer file that holds a value of the run's credentials, never the value. The action does not comment on the pull request, because that needs a token with write access and a run without a pull request has nowhere to comment; a workflow that wants a comment reads the `build-cache` output. Linux runners are the cheapest hosted runners and the only ones the action supports. Each job gets its own machine, so runs of different jobs never share a Docker host.

## Common refusals

| Refusal | Fix |
| --- | --- |
| the repository is not allowed | add its path to `allowedRepositories` and restart the hub |
| `dirty` | commit the listed files; inside a submodule, commit there and then commit the new pin in the umbrella |
| `submodule` | run `git submodule update --init --recursive` in the main checkout of the allowed repository; the message names the gitlink, which a path of the declaration references |
| `missing`, `schema`, `confinement`, `host-api`, `ports`, `compose` | the field the message names; see [harness](harness.md#reading-the-declaration) |
| a suite name is needed | pass `--suite`; the message lists the commit's suites |
| the seal check fails | a service reaches outside the run at network level `sealed`, or binds a path outside it; the report's seal result names the assertion ([sealing](sealing.md)) |
| the seal could not be checked: `control.tcp: no control` (or `control.dns`, `control.udp`) | the hub config sets `seal.strict: true` and the host has no direct route to the internet, so the probe's control cannot reach outside. Remove `seal.strict` to skip such a control, with the report listing it as not proven, or give the host a route ([sealing](sealing.md#controls-that-cannot-reach-outside)) |
| the seal could not be checked: `control.host: no control` | the probe could not reach the host canary from `egress`: a firewall between containers and the host, or a daemon whose `host-gateway` points elsewhere ([sealing](sealing.md#probes)) |
| the seal check names a submodule that no declared path references | a bind, build context, dockerfile or config file reaches a submodule the run leaves out; a whole-tree bind, `build: .` at the repository root or a bind of `${RUN_BUILD}` reaches every submodule. Name the submodule under a declared path, such as `inputs.dirty`, or narrow the path ([harness](harness.md#git)) |
| boot fails | the notice names the service that exited non-zero, died or stayed unhealthy, and the run's tail holds the last 40 lines of its log, masked: the run's page shows the tail, and `cockpit runs report <id>` prints its last lines. The containers stay stopped until the run is destroyed |
