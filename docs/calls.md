# Traced calls

This page holds the rules of traced calls: which spans make a call, how its target is named, how it is tied to a step, what a live, destroyed or imported run shows, and what is masked and never shown. The code is in `internal/calls` (the derivation), `internal/hub/api` (the view and its cache) and `internal/hub/screen` (the Calls screen). When this page and the code disagree, this page is fixed first and the code follows.

Traced calls answer one question: which service called which, in what order, during a flow or a step? They come from the spans the services already export through `telemetry.otlp` ([OTLP signals](signals.md#otlp-signals)) and from the runner's own spans, so a run has them without `--wire`. A call holds who called whom, the method, the route, the status and the times. The query, the headers and the bodies are the job of the [wire record](wire.md).

## What the calls are read from

The hub derives the calls and their ties from the run's signal stream each time someone reads them. It reads nothing else for them: not `result.json`, not the wire record, not the logs. The view adds only each step's title from the manifest.

- **Service spans** are the spans of the collector `otlp`. A service span's service is its `service` attribute, and its kind is `span.kind` ([OTLP receiver](harness.md#otlp-receiver)).
- **Runner spans** are the `step:<flow>/<step>` and `call:<flow>/<step>/<n>` spans of the collector `runner` ([runner spans](signals.md#runner-spans)). A `step:` span is a **window**, from its start to its end. A `call:` span is a request the runner recorded, a **runner call**.
- Spans of every other collector take no part: the hub's `pipeline` spans and the spans collector scripts emit.

A **runner-started trace** is the run trace, whose id is the run id, or an exec trace `<run id>/exec/<name>`. Only the runner starts these traces: a service span joins one only through a request that carries the runner's `traceparent` ([trace context](signals.md#trace-context)), sent by the runner or passed on by the services in between.

A span is known by its trace and its id, because every exec trace repeats the ids `step:` and `call:`. A parent is looked up in the span's own trace, and a link in the trace it names. A link keeps the `w3c:` form of its trace id while the span's own trace id is mapped ([OTLP signals](signals.md#otlp-signals)), so a link that names `w3c:<tracectx.TraceID(run id)>` is looked up in the run trace, and one that names `w3c:<tracectx.ExecTraceID(run id, name)>` in the exec trace `<run id>/exec/<name>`. The calls read the winning revision of each span ([reads](signals.md#reads)).

A parent `w3c:<id>` that equals the `spanId` attribute of a `call:` span in the same trace reads as that `call:` span. The report rewrites such parents to `call:<flow>/<step>/<n>` (`signal.Reparent`), so the calls are the same before and after it.

## What one call is

A call joins a **caller side**, the span that sent it, and a **target side**, the span that served it. Either side may be missing.

A span is a target side by the first rule of this table that holds:

| Rule | The span | Its caller side | The call |
|---|---|---|---|
| 1 | its parent is a runner call | that `call:` span | `cockpit-runner` to the span's service |
| 2 | its parent is a service span of another service | that parent | the parent's service to the span's service |
| 3 | it is `server` or `consumer`, and its parent is a `client` or `producer` span of its own service | that parent | the service to itself |
| 4 | it is `consumer`, and it links to `producer` spans the stream holds | each linked span, one call per link | the producer's service to the span's service |
| 5 | it is `server` or `consumer` in a runner-started trace, and its parent is a span the stream does not hold | none | `cockpit-runner` to the span's service |
| 6 | it is `server` or `consumer`, and it has no parent or a parent the stream does not hold | none | an unknown caller to the span's service |

Any other span is no target side. A span whose parent is a span of its own service is inner work of that service, unless rule 3 holds. A caller side with several target sides makes one call for each.

A runner call, or a `client` or `producer` span, makes one call of its own, with no target side, when neither it nor any span below it in its own service is the caller side of a call above, and no span below it in its own service is a `client` or `producer` span. A client span that wraps a second client span, or an internal span that sent the request, therefore makes no second call, and only the innermost client span of a request whose target exports no span makes one.

| The span | The call |
|---|---|
| a runner call | `cockpit-runner` to the address of the runner call |
| a `client` or `producer` span | its service to its address, or to an unnamed target when it has none |

Rules 1 and 2 need no span kind. A run whose spans were stored before the receiver kept kinds therefore still shows every runner call and every call whose target exports spans. Rules 3 to 6 and the calls without a target side need the kind. No rule guesses a kind from attributes.

### The fields of a call

The call's **client span** is its caller side when that side is a runner call or a `client` or `producer` span. A caller side of any other kind, such as the server span of a service that passed its context on without a client span (rule 2), is the work that made the call and not the call itself, so the call then has no client span.

- `started`, `finished` and `outcome` are the start, the end and the span status of the client span, or of the target side when the call has no client span. `durationMs` is the time from `started` to `finished`.
- `method` and `status` read the client span first and the target side second. `path` reads the target side first, so a server's route template wins over the raw path its caller sent, and the client span second. The table in [the attributes the calls read](#the-attributes-the-calls-read) gives the keys and their order.
- A runner call's client-span fields are the attributes `method`, `path` and `status` of its `call:` span, and its address is its `host` attribute without the port.
- `method` is in upper case. When no attribute gives one, a word of the span name that is an HTTP method (`GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `TRACE`, `CONNECT`) does.
- `path` has no query. When no attribute gives one, a word of the span name that starts with `/` does. When neither a method nor a path is found, the path is the span name cut to 120 characters, so a database or custom span still reads. Every word of that name that starts with `/` or holds `://` loses its query first, and a `?` in any other word, such as a placeholder of a database statement, stays.
- `status` is a whole number from 100 to 599, written as a number or as a string of digits. Any other value is no status, and a call without one has status 0.
- A span name is read in the same order as the attributes of that field.

## The attributes the calls read

Each field takes the first key in this table that has a value, in the order of the rows for that field. A value the field cannot read counts as none, such as a URL without a host or a status that is not a whole number from 100 to 599. A path with a segment `*`, `**` or `{*<name>}` is a catch-all route that names no route, so it counts as none too, whether it comes from a key, the path of a URL or a word of the span name, and a server that forwards everything under one such route lets the path its caller sent show. The address is read from the client span only.

| Key | Read for | Read as |
|---|---|---|
| `peer.service` | address | the value |
| `server.address` | address | the value |
| `net.peer.name` | address | the value |
| `client.name` | address | the value |
| `url.full` | address | its host, without the port |
| `http.url` | address | its host, without the port |
| `messaging.destination.name` | address | the value, on a `producer` span only |
| `http.request.method` | method | the value |
| `http.method` | method | the value |
| `method` | method | the value |
| `messaging.operation.type` | method | the value |
| `messaging.operation` | method | the value |
| `http.route` | path | the value |
| `url.path` | path | the value |
| `http.target` | path | the value |
| `uri` | path | the value |
| `url.full` | path | its path |
| `http.url` | path | its path |
| `messaging.destination.name` | path | the value |
| `http.response.status_code` | status | the value |
| `http.status_code` | status | the value |
| `status` | status | the value |

`TestTheAttributeTableMatchesTheCallsDocumentBothWays` compares this table with the lists the derivation reads, field by field and in order.

## How a target is named

The first row that applies names the target:

| `named` | The target is | When |
|---|---|---|
| `served` | the service of the target side | the call has a target side |
| `alias` | the service that served other calls to the same address | the call has no target side, and its address is an alias |
| `addressed` | the address as the client span holds it | the call has no target side, and its address is no alias |
| `none` | `""`, which the screen calls `unnamed` | the call has no target side and no address |

Every call that has both a target side and an address teaches that address the service of its target side. An address is an alias when it was taught exactly one service. Addresses compare without case. Aliases are learned from every call of the stream before any call is named, so an alias also names a call that started before the call that taught it.

An address that starts with `cockpit-` names a harness service and is never an alias, because one harness service forwards to many. In a run with `wire` on, a service reaches its neighbours through `cockpit-wire`, so its client spans name `cockpit-wire` as their address while the span below names the real service. The served name wins, and a call to a service that exports no span reads `cockpit-wire` (`addressed`). The Wire tab of such a run names the real target.

A target that no call names as `served` is **untraced**: the service exported no span for those calls, which does not mean that nothing reached it. The view marks it in `targets`, and the screen marks its lane.

## Tying a call to a step

The link words mean what they mean in the [wire record](wire.md#tying-a-call-to-a-step): `exact`, `traced`, `background`, `time` and `none`. Only the evidence differs: the spans, never the timing between calls. A traced call is never `nested`.

The **steps** of the view are the `step:` spans of the run trace in the order they started, each with the attributes `flow`, `step` and `status` the report gave it. Every `step:` span of the run trace and of each exec trace is a window. A call started inside a window when it started at or after the window's start and, cut to the millisecond, at or before its end. When several windows hold the start, the one that started last counts.

| Link | Rule |
|---|---|
| `exact` | the call is a runner call, and its step is the `step:` span its `call:` span hangs under; or the call is a call of rule 5 that started inside a window of its own trace, which is its step. A parent the stream does not hold in a runner-started trace is a request of the runner: one the report has not added yet, or one past the runner's limit of 50 per step |
| `traced` | walking up from the call's caller side, that span included, reaches the target side of another call, which becomes the parent |
| `background` | the walk ends at a span with no parent that is the target side of no call, such as a scheduled task or a message sent with no parent. A call of rule 6 whose target side has no parent is `background` too. `root` keeps the name of the span the walk ended at, cut to 120 characters |
| `time` | the walk breaks at a parent the stream does not hold, and the call started inside a window |
| `none` | the call started outside every window, and nothing above ties it |

- A call without a caller side walks from its target side, which is a root or has a parent the stream does not hold. A call of rule 5 outside every window therefore falls to `none`.
- A walk that comes back to a span it passed breaks there. So does a walk that reaches a call whose own walk is the one that led to it, when the span chains of two calls lead to each other: the call reached second takes no parent, and the first keeps it as its parent. Calls are walked in the order of their numbers, and a walk that reaches a parent walks that parent first.
- When the walk reaches a span that is the target side of several calls (rule 4), the earliest of them is the parent.

A call is **tied** to a step when it is `exact`, or `traced` below a tied call. A tied call belongs to its parent's step, so work that a step started and that ran on into a later step stays with the step that caused it. Every other call is listed under the step whose window it started in, and outside every step when there is none. A `traced` call below an untied parent takes the parent's step only when it started outside every window. `depth` counts the tied links that lead to a call within its step.

The same stream gives the same calls, numbers and ties whatever order its spans arrived in.

`why` says a call's link in one sentence that names its evidence:

- `exact`, a runner call: the runner sent this request for step `<step>`, with the span id it carried when it carried one.
- `exact`, a call of rule 5: a request of the runner that the stream holds no record of started this span while step `<step>` ran.
- `traced`: the span chain of this call leads to call `<seq>` (`<caller>` to `<target>`), and the step the call is listed under.
- `background`: the span chain starts at a root that no call started, with the root's name, and the step the call ran during.
- `time`: the call started while step `<step>` ran, and its span chain breaks at a span the stream does not hold.
- `none`: the call started outside every step.

A call whose step is a step of an exec names the exec beside the step.

## Exec traces

`cockpit runs exec` adds a trace `<run id>/exec/<name>` with its own `step:` and `call:` spans, and reparents the service spans under its requests the same way ([runner spans](signals.md#runner-spans)). Its calls follow every rule above, so its runner calls are `exact` to the exec's steps and the calls below them are `traced`. The steps of the view are the suite's, because the Flows explorer shows the suite's run. A call whose step is a step of an exec is therefore listed under Outside any step, and carries `exec`, the exec's name.

A late span of an exec that arrives after a hub restart keeps its `w3c:` trace id ([OTLP signals](signals.md#otlp-signals)), and its call reads as one of a trace of its own.

## Before the report

The report appends the runner's spans, so a run that has not reached its report has no window and no runner call.

- Every call is listed under Outside any step, and `tied` is false.
- A service span under a request of the runner still makes a call from `cockpit-runner` by rule 5, as soon as the service exports it.
- Once the report has appended the runner's spans, the next read ties the calls to steps.

A run that ended before its report has no runner spans, so its calls are never tied.

## Reading the calls

`GET /api/runs/{id}/calls` answers a `CallsView`, and `GET /api/runs/{id}/calls/{seq}` a `TracedCallView` ([api](api.md#response-shapes)). The Calls screen is `/runs/{id}/calls`, the `Calls` tab of each flow and step under Flows ([screen](screen.md#flows)).

- **Nothing is stored.** The hub writes no file for the calls. It reads the stream through the masked read that `/signals` uses: the live stream, or the frozen copy in the report bundle once the run is destroyed (`source: bundle`), which is also how an imported run reads. The bundle archive holds the stream and no calls of its own ([bundle archive](export.md)).
- **The cache.** The hub keeps the parsed spans of up to four runs. A run leaves the cache after ten idle minutes, and starts over when its source moves from the live stream to the bundle, or when the stream has dropped records since the cache's last read for any reason other than `container-quota`, because a dropped span leaves the stream and must leave the calls with it. Container log lines are never spans, so their drops keep the cache. Each read takes only the signals after the last one read, and derives the calls again only when a span changed. The cache keeps at most 200,000 spans of a run. Past that, later spans are not read, and the view says `capped`.
- **Numbers.** Calls are numbered from 1 in the order they started, then by trace, then by the ids of their caller side and their target side. The same spans always get the same numbers, so a finished run's numbers are fixed. While spans still arrive, a span that started before others moves the numbers after it.
- **Masking.** Every string the view sends passes the run masker on each read, so a value the run learns after its spans were read is masked too. The cache reads the stream only through the masked read.

## What is never shown

A call carries no body, no query and no header, and no attribute other than the ones in [the attributes the calls read](#the-attributes-the-calls-read). The call panel links to the span in the Trace view, which shows that span's attributes as the stream holds them, masked like every signal. Who called whom with the bodies is the wire record's question.

## Limits it inherits

- **The OTLP quota.** The stream keeps 20,000 records per service and drops the oldest ([frozen segment and tail](signals.md#frozen-segment-and-tail)). A call can lose a side when one of its spans was dropped, and a service span whose parent was dropped in a runner-started trace reads as a call of rule 5. `dropped` counts the records the quota dropped, and the screen says so.
- **The receiver's cuts.** Every string is cut to 1 KiB, so a longer route or address is cut. A span whose line would pass 64 KiB lost its attributes other than `service` (`attrsDropped`), so its call reads its method and path from the span name. Its kind and its parent stay ([OTLP receiver](harness.md#otlp-receiver)).
- **Services that export nothing.** A call from such a service has no caller side, so its target reads an unknown caller (rule 6). A call to such a service exists only when its caller has a `client` or `producer` span. A service that passes on a context of its own without exporting its spans leaves the span below with a parent the stream does not hold, which reads as rule 5 in a runner-started trace and as rule 6 elsewhere.
- **Clocks.** Service spans carry their service's clock and runner spans the runner's. In one environment both read the host's clock, so the windows hold the calls they ran during.
