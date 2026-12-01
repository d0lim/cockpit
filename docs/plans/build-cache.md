# Build cache plan

Goal. A commit that `cockpit run` builds on a fresh machine, such as a GitHub Actions runner, reuses the image layers that an earlier run of the same repository built, so the build stage takes the time of what changed rather than the time of everything.

## The problem

A hub keeps its Docker host between runs, so its builds reuse the daemon's layer cache. A hosted Actions runner starts with an empty daemon, so every `cockpit run` there downloads every dependency and compiles every image again. One consumer measured 25 minutes for a joint suite in Actions, 15 of them in the build stage.

A consumer cannot fix this alone. Its compose files come from the commit, so a cache setting written there applies to hub runs as well. The hub passes compose only the environment named in `compose.dockerPassEnv`, so a CI job cannot switch a setting on through a variable.

## Measurement

A synthetic image (a Maven Spring Boot app: JDK and Maven install, a `dependency:go-offline` layer, then a source layer) was built on `ubuntu-latest` (Docker 29.4.2, containerd image store, Compose 5.1.3) by `docker compose build`. Cold builds on an empty daemon and an empty cache. Warm builds on a fresh machine with a source change and the cache from the cold job. One run each, so differences of a few seconds are noise.

| Mode | Cold build | Warm build | Cache transfer |
| --- | --- | --- | --- |
| no cache | 60 s | 51 s | none |
| `type=gha` | 76 s | 31 s | inside the build |
| `type=local` with `actions/cache` | 69 s | 32 s | restore 5 s, save 3 to 4 s (about 600 MB) |

Findings that shape the design:

- The default `docker` driver exports and imports both cache types on this runner, because the containerd image store is on. No `docker-container` builder is needed, so images still load straight into the daemon and a Dockerfile can still use an image another service built.
- Compose builds through Bake, and Bake refuses a local cache directory outside its working directory (`additional privileges requested: pass "--allow=fs=<dir>"`). `docker compose build` has no flag to grant it. Running the build call with the cache directory as its working directory passes, and the build contexts outside that directory still build.
- Both cache types cut the warm build by about the same amount. The local type adds a few seconds to move the cache in and out.

## Decisions

- The cache lives in cockpit core as a directory, `cockpit run --build-cache <dir>`, and the GitHub storage lives in the action. Core stays free of any CI vendor, and the same flag works with any CI cache or a persistent directory. The hub does not take the flag, because its daemon keeps its own layer cache.
- The local type, not `type=gha`. Measured speed does not separate them. The local type keeps the cache on the machine until the run lets it go, so cockpit can check it before it leaves (next decision). The `gha` type uploads layers to GitHub during the build, out of cockpit's reach, and would need the job's `ACTIONS_RUNTIME_TOKEN` passed through cockpit.
- The cache is a new way for run data to leave the machine, so it passes a gate. A layer can hold a run credential: a Dockerfile that copies a generated env output, or a build arg interpolated from `.env`. After a successful build, every blob that the run added to the cache, and only those, is scanned for the run's credential values with the run masker's value list and its encoded variants. Gzip blobs are scanned decompressed. Blobs the cache already held came from earlier runs and cannot hold this run's freshly generated values. A hit drops the whole new cache and keeps the old one, the build stage line names the service and the blob digest and never the value, and the run goes on. The redaction patterns are not applied, because dependency jars carry test keys that match them and would drop every cache.
- The harness writes the cache references, so every compose call keeps the one file set that `docs/harness.md` describes. With `--build-cache`, each service of the model that declares `build` gets `cache_from: type=local,src=<dir>/<service>` and `cache_to: type=local,dest=<dir>/<service>.next,mode=max`. Without it the harness does not change, so `HarnessVersion` stays.
- The new cache is written beside the old one and swapped in only after the gate passes. The run removes stale `.next` directories before the build, so a run that stopped halfway leaves nothing the next run can mistake for a cache.
- The action input `build-cache` defaults to `true`. The action restores the newest entry under the prefix `cockpit-build-<os>-<arch>-`, passes `--build-cache`, and saves under a key that ends in the hash of the cache's index files, so a run that changed nothing saves nothing.

## Alternatives

| Alternative | Why not |
| --- | --- |
| `type=gha` | Layers leave during the build, so the run cannot check them first. The job token would pass through cockpit. |
| A cache overlay passed only to the build call | The static seal and the build would read different file sets. |
| A `docker-container` builder | Not needed on the measured runner. It would also stop a Dockerfile from using an image that another service built. |
| Granting Bake `fs` entitlements globally (`BUILDX_BAKE_ENTITLEMENTS_FS=0`) | It would also let a commit's own `cache_to` write anywhere on the host. |
| Saving and loading whole images by their image keys | It helps only when no image input changed. A consumer whose image key covers its whole backend rebuilds on almost every commit. |

## Checklist

- [x] Docs first: `docs/harness.md` (cache references, the build call's working directory), `docs/sealing.md` (usage, the gate), `docs/hub.md` (action input `build-cache`). Evidence: the docs commit that follows the plan. Writing them settled four rules the decisions left to the implementation, each checked on Docker Desktop (Compose 5.6.1) before it was written down. The references are tagged `!override`, so a commit's own `cache_to` cannot write beside the gated cache: `docker compose config` printed only the run's references for a service that declared its own `cache_from` and `cache_to`. Compose accepts the service names `..`, `a.b` and `app.next`, so only names of letters, digits, `_` and `-` get references. The build stage locks the directory, because two headless runs may share it and one could swap in the other's unscanned files. A file counts as old only at `blobs/sha256/<hex>` when the old cache holds the same path and the new file hashes to `<hex>`, so the gate does not trust a name; `index.json`, `oci-layout` and `cache.lock` are always scanned.
- [ ] `cockpit run --build-cache <dir>`: parse, refuse a path with `,` or `=`, harness references for services that declare `build`, build call run from the cache directory.
- [ ] The gate with allow and deny tests and a mutation record.
- [ ] Action input `build-cache`, restore and save.
- [ ] `make verify` in a clean copy.
- [ ] CI green on the PR, the `action` job running with the cache.

## Left open

- A commit's own `cache_from` and `cache_to` are not checked by the static seal. A `cache_from` from an outside registry could bring in layers that the pinned commit did not build. This predates the build cache.
- A measured warm run in the consumer that took 25 minutes.
