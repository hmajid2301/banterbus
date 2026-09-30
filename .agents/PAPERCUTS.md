# Papercuts

Small, recurring friction that a *different* contributor in this repo would hit too, and that
the repo itself can sand down. Not for product bugs (those are tracked as real work) and not
for one machine's setup or a transient flake. See `.agents/skills/papercuts/SKILL.md`.

## Open

- [ ] `2026-09-22T05:30:00Z` — `pi` — `docker/otelcol.yaml` is a second, stale OpenTelemetry collector config that nothing mounts (compose runs `docker/config.alloy`): its HTTP receiver is on `0.0.0.0:14317` and its metrics exporter points at a `prometheus:9090` service that does not exist in `docker-compose.yml`. It is the obvious file to open when telemetry is broken and it will send you down the wrong path. Fix: delete it, or point it at the same topology as `config.alloy`.

## Resolved

- [x] `2026-09-21T23:07:25Z` — `pi` — **skill/compose port mismatch.** The `playing-banterbus` skill started the app with `BANTERBUS_REDIS_ADDRESS=localhost:6379` while `docker-compose.yml` publishes redis on `${REDIS_PORT:-16379}`, pinned the app to `:8081` (taken on shared hosts), and neither `task run` nor `task dev` passed the compose ports to the app at all (`BANTERBUS_DB_PORT` defaults to 5432, `BANTERBUS_REDIS_ADDRESS` is unset) — so the app silently talked to whatever postgres answered on 5432. Resolved `2026-09-22` by `dotenv: [".env"]` + derived `BANTERBUS_DB_PORT`/`BANTERBUS_REDIS_ADDRESS` in `Taskfile.yml`, matching exports in `shell.nix`, and correcting the skill's environment section.

- [x] `2026-09-21T23:07:25Z` — `pi` — **OTLP exporter log flooding.** Running the server outside the dev shell flooded the log with `failed to upload metrics/traces/logs` (the SDK defaults to an unconfigured `localhost:4318`), burying real `state machine failed` errors during triage. Resolved `2026-09-22`: exporters are only created when an OTEL endpoint is explicitly configured, and `otel.SetErrorHandler` now rate-limits SDK errors per message and in total (`internal/telemetry/telemetry.go`).

- [x] `2026-09-22T05:25:00Z` — `pi` — **Alloy OTLP receiver listened on the wrong container ports.** `docker/config.alloy` bound `14317`/`14318` inside the container while compose publishes `${OTEL_GRPC_PORT:-14317}:4317` and `${OTEL_HTTP_PORT:-14318}:4318`, so every export from the app died with `connection reset by peer` / `EOF` and nothing ever reached Tempo/Loki. Resolved `2026-09-22` by binding `0.0.0.0:4317`/`0.0.0.0:4318` (matching the OTLP conventions and lettucego's collector config); verified with `curl -X POST http://localhost:14318/v1/traces` → 200 and a real `banterbus` trace visible through Grafana → Tempo.

- [x] `2026-09-22T05:16:00Z` — `pi` — **The dev shell could not build: `playwright-1.52.0-linux.zip` is a 404.** `flake.nix` pinned `pietdevries94/playwright-web-flake/1.52.0`, which fetches its driver from the retired `playwright.azureedge.net`, so `nix develop .` (and therefore direnv) failed outright and all Go tooling was unavailable. Resolved `2026-09-22`: bumped the input to `1.61.1`, which downloads from `cdn.playwright.dev`.

- [x] `2026-09-22T05:26:00Z` — `pi` — **Templ generator drift dirtied the tree.** The dev shell provides templ `v0.3.943` while `go.mod` pins `v0.3.1020`, and the `*_templ.go` in git were generated with the newer one — so simply running `task dev` (its `templ generate -watch`) rewrote 24 generated files with version/formatting churn that has nothing to do with the change under test. Resolved `2026-09-22`: `Taskfile.yml` generates through `go run github.com/a-h/templ/cmd/templ@v0.3.1020` — the version pinned in `go.mod` (`cmd/templ` is a nested module, so the `@version` cannot be resolved from the parent module and must stay in sync with `go.mod`) — for both `watch` and `generate`.
