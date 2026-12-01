# Hub API and CLI

This page holds the hub's HTTP routes, the event stream, the request guard and the `cockpit runs` commands with their exit codes. The code is in `internal/hub/api`, `internal/hub/sse`, `internal/hub/cli`, `internal/hub/server` and `internal/hub/labels`. When this page and the code disagree, this page is fixed first and the code follows. `TestAPIDocumentRouteTableMatchesTheRegisteredRoutesBothWays` compares the route table below with the routes the handler registers.

## Starting the hub

`cockpit hub` starts the hub. It:

1. resolves the state directory (`COCKPIT_HOME`, then `$XDG_STATE_HOME/cockpit`, then `~/.local/state/cockpit`),
2. refuses a directory that holds the previous cockpit's layout and exits 3,
3. reads `config.yaml`,
4. takes `hub.lock`,
5. registers its state directory in the hub registry (`docs/screen.md`); a registry it cannot write is logged and does not stop the start,
6. listens on `127.0.0.1` at `COCKPIT_PORT` (default 7710) and on no other address.

`server.Run` takes a `Builder` that returns the scheduler and the optional sources: signals, collector status, run services, suite names and the run masker. The builder receives the shared event bus and the signal stream registry (`server.Streams`, an alias of `signal.Registry`). A component that appends signals must take its stream from that registry, so reads and writes share one index. The builder in `cmd/cockpit` is the run pipeline (`pipeline.New`): it passes the registry to the pipeline, so the report stage, the collector supervisor, the signal and state ports and the API read one stream per run. It answers with the collector supervisor's status, the run's declared ports, the suite names that the default declaration (`.cockpit/project.yaml`) of a worktree declares at a commit (default `HEAD`; only the files of the suites directory whose name is a suite name, so `<name>.test.ts` beside a suite is not one) and the run masker, closes the supervisor on shutdown, and publishes each pipeline on the bus as `job` events (`jobId` `<run>/pipeline`, `title` `pipeline`): `start` when it begins, one `out` per masked line, and `exit` with `code` 0 for a passed run and 1 otherwise. Run ports carry their declared `open` mode.

## Guard

Every request passes `api.Guard`:

- The `Host` header must be `127.0.0.1:<port>` or `localhost:<port>`, on every method. This stops DNS rebinding.
- A request with an `Upgrade` header (the screen's WebSocket, `docs/screen.md`) needs `Origin: http://127.0.0.1:<port>` or `http://localhost:<port>`, on every method.
- `POST` also needs `Origin: http://127.0.0.1:<port>` or `http://localhost:<port>` and `X-Cockpit: 1`. It then passes `http.CrossOriginProtection`, which refuses a browser request marked `Sec-Fetch-Site: cross-site`.
- A refusal is 403 with `{"code": "FORBIDDEN", "message": "forbidden:<reason>", "error": "forbidden:<reason>"}`. The reason is `host`, `origin`, `header` or `cross-origin`.

The CLI sends `Origin` and `X-Cockpit` on every write.

## Routes

| Method | Path | Answer |
|---|---|---|
| GET | `/api/events` | event stream for `?target=hub` (default) or `?target=<run id>` |
| GET | `/api/suites` | `SuitesView` of the default declaration's suites for `?worktree=<path>`, read at `&commit=<ref>` (default `HEAD`) |
| GET | `/api/runs` | `HubList` |
| POST | `/api/runs` | 202 `Submitted` |
| POST | `/api/runs/import` | 201 `Imported` for a bundle archive sent as `application/gzip`, or an artifact zip that holds one as `application/zip` |
| GET | `/api/runs/{id}` | `RunDetail` |
| POST | `/api/runs/{id}/{op}` | `OpReply` for `keep`, `unkeep`, `stop`, `resume`, `destroy` (200) and `abort` (202, for the active pipeline or a running exec); `ExecView` for `exec` |
| GET | `/api/runs/{id}/report` | `ReportView` |
| GET | `/api/runs/{id}/export` | the bundle archive as `application/gzip` |
| GET | `/api/runs/{id}/kit` | `KitView` |
| GET | `/api/runs/{id}/flows/{flow}` | `FlowView` |
| GET | `/api/runs/{id}/source` | `SourceView` for `?file=<path>` |
| GET | `/api/runs/{id}/events` | event stream of that run |
| GET | `/api/runs/{id}/signals` | `SignalsView` for `?after=<seq>&limit=<n>` |
| GET | `/api/runs/{id}/calls` | `CallsView` for `?flow=&step=&scope=&target=&offset=&limit=` |
| GET | `/api/runs/{id}/calls/{seq}` | `TracedCallView` |
| GET | `/api/runs/{id}/wire` | `WireView` for `?take=&flow=&step=&scope=&target=&offset=&limit=` |
| GET | `/api/runs/{id}/wire/{seq}` | `WireCallView` for `?take=` |

- There is no `/api/state` and no route for a manually started stack.
- Every path outside `/api/` is the screen (`internal/hub/screen`, `docs/screen.md`), behind the same guard: its pages and assets on `GET`, its live connection on `GET /live`, and its run actions on `POST`, which need the same `Origin` and `X-Cockpit` as `/api/` writes. An unknown `/api/` path answers a 404 failure body, never the screen.
- Every `{id}` must match the run id pattern (400) and name a known run (404).
- A failure is `{code, message}`, plus `files`, `run` (a `RunItem`) or `candidates` when they apply. The codes are listed in `api.Codes`.
- The submit body is `{worktree, commit, suite?, submitter?, new?, wire?, declaration?}`. `wire: true` records the run's service calls ([wire record](wire.md)) and is refused with `REJECTED_NO_HARNESS` when the commit declares no `wire.routes`. `declaration` names the declaration file `.cockpit/<name>.yaml` the run reads ([more than one declaration](hub.md#more-than-one-declaration)); leave the field out to read the default. An empty or whitespace-only string, or a value that is not a string, answers 400 `BAD_REQUEST` with `declaration is empty or not a string`. A string that is not such a file answers 400 `BAD_REQUEST` with `the declaration must be a file .cockpit/<name>.yaml whose name is lowercase letters, digits and -, got "<value>"`. Neither creates a run. A commit without the file is refused with `REJECTED_NO_HARNESS`. The submitter is the body field, then the `X-Cockpit-Submitter` header, then `ui`. `?force=1` on an operation acts on another person's run.

### Response shapes

The tests check every answer against a JSON Schema generated from the Go struct.

Because that schema follows the struct, it cannot see a field that disappears. `internal/hub/api/testdata/response-fields.json` is the committed baseline of every field path of `RunItem`, `RunDetail`, `HubList`, `ReportView`, `ExecView`, `FlowView`, `SourceView`, `SignalsView`, `KitView`, `CallsView`, `TracedCallView`, `WireView`, `WireCallView`, `Imported` and `Problem`, with its wire type (`string`, `integer|null`, `array of object`, `map of string`, `custom <Go type>` for types with their own JSON encoding) and `, optional` when the field is omitted when empty. `TestEveryResponseFieldInTheBaselineKeepsItsNameAndTypeAndNewFieldsPass` fails when a baseline field disappears, changes type, or becomes optional, and passes when fields are added. After adding a field, record it so it is protected too: `COCKPIT_UPDATE_API_BASELINE=1 go test ./internal/hub/api -run TestEveryResponseFieldInTheBaselineKeepsItsNameAndTypeAndNewFieldsPass`, and commit the diff. A removal or a type change is a breaking change of the API: regenerate the baseline the same way only when the break is deliberate, and say so in the commit message.

- **`RunItem`**: the run's state and identity fields, `phaseLabel` and `verdictLabel`, and `stageStartedAt`, the start of the stage the run is in now (absent when the run is not in a stage or its record holds no open entry for it), `wire`, true for a run submitted with `wire` and absent otherwise, and `declaration`, the declaration file the run read, `.cockpit/project.yaml` for a run that named none and for a record written before the field existed. It keeps every field the previous hub sent except its harness flag, and adds `hostApi` and `cockpitVersion`.
- **`RunDetail`**: a `RunItem` plus image keys and digests, the runner image, the tail, `allowedEvents` (`stop`, `resume`, `destroy`, `abort`; only `abort` while an exec holds the run; never `resume` on a kept run pinned to a host API the hub does not serve or made by another harness version) and `services`. Each service is `{name, service, port, hostPort, label, open?}`, where `open` is the declaration's open mode (`browser`, `link` or `copy`).
- **`HubList`**: `runs` (`RunItem` rows), `orphans`, `foreign`, `hubs`, `pool`, `up`, `dockerDown`, `tickError` and `servedHostApis`, the host API versions this hub serves. An orphan is `{project, running, hub?}`, where `hub` is the id of the registered hub that holds the run's record. `foreign` names the running compose projects without the cockpit label. `hubs` is the hub registry, this hub first: `{id, name, home, self, up, url?}`, with `url` only while the hub is up. The screen shows only the overview and the pipeline of a run outside that set.
- **`ReportView`**: one of four statuses.
  - `pending` while the run is queued or active.
  - `redaction-failed` with the bundle paths the rescan caught.
  - `meta-only` with the failed stage, notice and tail when there is no bundle.
  - `bundle` with `summary`, `meta`, `flows`, `steps`, `stoppedAt`, `notProven` and `reportDir`.
- **Export**: `GET /api/runs/{id}/export` answers no JSON on success. Its body is the bundle archive of the run ([bundle archive](export.md)), built whole before the first byte, with `Content-Disposition: attachment; filename="<id>.tar.gz"` and `Content-Length`. Every file in it passes the read layer of its kind with the run masker. It answers 409 `NOT_AVAILABLE` before the report or without a run masker, 409 `READ_REFUSED` with `files` when the rescan discarded the bundle or the bundle holds an entry that is not a regular file, and 404 when the run ended without a bundle.
- **Import**: `POST /api/runs/import` takes a bundle archive as its body, sent as `application/gzip`, or the zip of a GitHub Actions artifact that holds one, sent as `application/zip`, and answers 201 `Imported`: `id`, `verdict`, `files` (the report files it stored) and `run` (a `RunItem`). The hub checks the archive before it stores anything and records the run as destroyed ([importing](export.md#importing)). It answers 415 `BAD_REQUEST` for another media type, 413 `BAD_REQUEST` for an archive over the import limits, 400 `BAD_REQUEST` with `files` for an archive that is not one the hub writes, 409 `READ_REFUSED` with `files` when the default masking rules still change a file, and 409 `CONFLICT_STATE` when a run with the same id is already in the hub.
- **`KitView`**: services, kit files, the `cockpit runs exec` command with the repeatable flows, and the report directory.
- **`ExecView`**: `exitCode`, `oomKilled`, `timedOut`, `flows`, `lines` and `reason`. On a run submitted with `wire`, `lines` ends with one `wire record:` line when the exec was not recorded or its take could not be stored. An exec whose runner could not run answers with a failure, and that line ends its reason.
- **`FlowView`** and **`SourceView`**: read from the bundle when it exists (`source: bundle`). Otherwise they are read live from `work/e2e` and `work/scripts` and pass the run masker (`source: live`). The live source view serves only files the manifest points to, and it refuses to answer without a run masker.
- **`SignalsView`**: the signal read (`signals`, `frozen`, `frozenSeq`, `dropped`, `resync`, `next`), `source` (`live`, or `bundle` for a destroyed run read from its frozen copy, `docs/signals.md`) plus `collectors`. Each collector entry is `{id, state, lastOkAt, failures, reason}`, where `state` is a `collect.State`: `armed`, `backoff`, `stopped` or `report-only` (a collector with no interval that runs only at the report). A run whose reads are refused answers 409 `READ_REFUSED`.
- **`CallsView`**: the [traced calls](calls.md) of a run, which the hub derives from the run's signal stream on each read and never stores. Both calls routes answer 409 `NOT_AVAILABLE` on a hub without a run masker or a signal store, 409 `READ_REFUSED` for a run whose signal reads are refused, and 404 for a destroyed run whose report bundle holds no frozen signals.
  - `source` is `live`, or `bundle` for a destroyed or imported run read from its frozen copy. `tied` is true once the stream holds the runner's step spans. `spans` counts the service spans read and `kindless` those of them without a kind. `dropped` counts the service records the stream dropped for its quota (`otlp-quota`). `capped` is true when the run passed the cache's 200,000 spans and later spans were not read.
  - `targets` lists every target the run's calls name, in the order of their first call, each with `name` (`""` for an unnamed target), `calls` (its count in the whole run) and `untraced` (true when no span served a call to it, absent otherwise).
  - `steps` lists the steps of the run trace in the order they started, with `flow`, `step`, `title` (from the manifest, when readable), `status` and the counts `exact`, `traced`, `background` and `time`. `outside` counts the calls listed under no step.
  - `calls` is one page of `TracedCall` rows in start order: `seq`, `caller` (`cockpit-runner` for the runner, `""` for an unknown caller), `target`, `named` (`served`, `alias`, `addressed` or `none`), `method`, `path`, `status` (0 when no attribute gives one), `outcome` (a span status), `started`, `finished`, `durationMs`, `link`, `parent`, `root`, `step` (the step it is listed under), `exec` (the exec whose step the call belongs to), `depth`, `trace`, `span` (the caller side's span id) and `served` (the target side's span id). `trace` is the trace of `span`, or of `served` when there is no `span`, as the stream holds it. `method`, `path`, `parent`, `root`, `step`, `exec`, `depth`, `span` and `served` are absent when empty, and `finished` when the span has no end. `total`, `offset` and `limit` mean what they mean on `WireView`; `limit` defaults to 200 and stops at 500.
  - The selection and its default are those of `WireView`, reported the same way in `scope`, `flow` and `step`, with the same 400 answers. A step or flow the view does not list answers 404, and so does every step or flow before the report. `?target=<name>` narrows the selection to the calls with that target, and a name the view does not list answers 404. `flow`, `step` and `target` take the names the view shows, so a masked name still selects its row.
  - Every string passes the run masker on each read, so a value learned after the spans were read is masked.
- **`TracedCallView`**: one call of the run `id`: `head` (a `TracedCall`), `flow` and `step` when it is listed under a step, and `why`, its link in words. A `seq` that is not a non-negative integer answers 400, and one the run does not hold answers 404.
- **`WireView`**: the wire record of a run submitted with `wire` ([wire record](wire.md)); any other run answers 404. A hub without a run masker answers 409 `NOT_AVAILABLE` on both wire routes.
  - `status` is `pending` before the run has a take, `ready` once it has one, and `none` when the run has ended without one. `state` and `detail` are the state of the suite take: `taken` when it is stored, otherwise `summary.wire` when the run has a summary. `discarded` is true when the redaction rescan discarded the report bundle. `takes` lists the stored takes.
  - `take` is the take shown: `?take=`, else `suite`, else the last one. `record` is its `WireStatus`.
  - `steps` lists the take's steps in run order with `flow`, `step`, `title` (from the manifest, when readable), `status` and the counts `exact`, `traced`, `nested`, `background` and `time`. `outside` counts the calls linked to no step. `routes` lists every declared route with `name`, `service`, `port` and `calls`, including routes with no call.
  - `calls` is one page of heads in start order: `seq`, `caller`, `target`, `port`, `method`, `path`, `status`, `outcome`, `withheld`, `started`, `replied`, `finished`, `durationMs`, `link`, `parent`, `route` (the last hop to the parent is a route match), `root` (where a `background` call's span chain starts), `step` (the step it is listed under) and `depth` (how many tied links lead to it within its step). `parent` can name a call of another step. `total` counts the calls of the whole selection, `offset` and `limit` say which page this is. `limit` defaults to 200 and stops at 500.
  - The selection is `?flow=&step=`, `?scope=flow&flow=` (every step of one flow, in start order) or `?scope=outside`. Without any of them, the view picks the first failed step, else the first step with calls, else the calls outside any step, and says so in `scope` (`step`, `flow` or `outside`), `flow` and `step`. `?target=<route name>` narrows the selection to one route. `flow`, `step` and `target` take the names the view shows, so a masked name still selects its row.
  - Every name and head passes the run masker on each read, so a value learned after the take is masked. The hub keeps up to four parsed take indexes, each dropped when its `index.json` changes or after ten idle minutes, so a list reads no body and parses a take once.
- **`WireCallView`**: one call: `head`, `flow` and `step` when it is linked to one, `why`, the link in words, and `call`, the stored call passed through `wire.Clean` with the run masker and the take's stored public fields. It reads one line of the record. An unknown take or `seq` answers 404.

## Event stream

`GET /api/events` and `GET /api/runs/{id}/events` are server-sent event streams for clients of the API. The screen does not use them; it has its own live connection (`docs/screen.md`). A stream sends no frame twice for one connection, and a reconnect with `Last-Event-ID` resends only what came after it. A stream's frames are:

- `runs`: the whole `HubList`, sent whenever it changes.
- `job`: one `sse.JobEvent` from the run's target, `{jobId, title, phase, text?, code?}`. `phase` is `start` (`text` is the command, when there is one), `out` (`text` is one output line) or `exit` (`code` is the exit code, present even when it is 0). The pipeline publishes it with `Bus.PublishJob` and the constructors `JobStarted`, `JobOutput` and `JobExited`.
- `log` and `services`: from the run's target.
- `signal`: one `contract.Signal` per frame, and it passes `schema/signal.json`.
- `resync`: a `{from, to}` gap of dropped signals. A client reads what it missed with `GET /api/runs/{id}/signals?after=<to>`.
- `signal-refused`: the run's signal reads were refused.

Rules:

- Each frame carries `id: <epoch>.<bus seq>.<signal seq>`. The epoch is the hub start time in milliseconds. The bus seq counts in memory and restarts at 1 when the hub restarts.
- A reconnect sends `Last-Event-ID`. With the same epoch, the stream resends only bus events after the bus seq and signals after the signal seq. With another epoch, or with a malformed id, it starts from the beginning.
- On subscribe, the stream replays the buffered events of the target and of the hub in seq order. The buffer holds 1000 events per target and kind. `runs` and `services` keep only their last snapshot.
- A subscriber that falls 256 events behind is dropped, and its client reconnects with its last id.
- The stream sends `: ping` every 15 seconds and flushes with `http.ResponseController`.

## CLI

`cockpit runs <submit|list|get|show|report|export|import|wait|keep|unkeep|stop|resume|destroy|abort|exec>` calls the hub at `COCKPIT_URL` (default `http://127.0.0.1:7710`).

- `submit` sends the git top level of the current directory, `--commit` (default `HEAD`), `--suite`, `--submitter` (then `COCKPIT_SUBMITTER`, then `cli`), `--new`, `--wire` and `--declaration` (sent as is; the hub checks it, and a refusal exits 3).
- `get` and `show` print the declaration file the run read on the commit line.
- `--wait` and `wait` poll the run until it settles. They reconnect for 60 seconds when the hub goes away.
- `exec <id> -- <flow id>` reruns one flow in a finished run whose environment is up.
- `export <id> [--out <file>]` downloads the run's [bundle archive](export.md) to `<id>.tar.gz` in the current directory, or to `--out`. It never replaces an existing file (exit 3), and a download that breaks off leaves no file (exit 2). `--json` adds `id`, `file` and `bytes`.
- `import <file>` sends a [bundle archive](export.md#importing), or the zip of a GitHub Actions artifact that holds one, to the hub, which records it as a destroyed run whose pages open like any other. It prints the run id, the verdict and the run's page. A run with the same id already in the hub is a conflict (exit 5), and an archive the hub refuses exits 3 or 5 as above. `--json` adds `id`, `verdict`, `files` and `url`.
- `--help`, `-h` or `help` prints the usage and exits 0, with or without a command.
- `--json` prints exactly one JSON object line: `{"schemaVersion": 1, "code": <stable code>, ...}`. The stable codes are `cli.StableCodes()`: the CLI's own codes plus the hub's `api.Codes`.

| Exit | Meaning |
|---|---|
| 0 | success, or verdict `passed` |
| 1 | verdict `failed` (also a runner exit code 1 from `exec`) |
| 2 | verdict `error`, a hub error (5xx) or an unexpected CLI error |
| 3 | refused (4xx other than 409) or a usage error |
| 4 | the hub does not respond; the message names `cockpit hub` |
| 5 | conflict (409) or verdict `aborted` |
| 6 | `--timeout` passed; the run keeps going |
| 7 | waiting on a person: the queue is blocked because every kept environment has keep on (`pool-all-kept`) |

## Labels

`internal/hub/labels` owns the words the screen and the CLI show: state, stage, wait, stop and destroy labels from `internal/hub/lifecycle`, verdict, collector state and flow status labels, and the CLI messages with `{name}` placeholders. The screen reads the same table in the hub process.
