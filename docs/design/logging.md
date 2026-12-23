---
layout: page
title: Logging
parent: Design overview
---

# Logging

The operator and its integration (central-services) sidecars emit **structured logs** through a shared
logging package, `pkg/logging`, built on top of [`rs/zerolog`](https://github.com/rs/zerolog). All
components — the operator process and every integration sidecar (`integrations/*`) — use the same package,
so log structure, levels, and configuration are uniform across the system.

## Configuration

Logging is configured with process command-line flags (bound in `pkg/logging/cli.go`):

| Flag | Default | Description |
|:--- |:--- |:--- |
| `--log.format` | `pretty` | Output format: `pretty` (human-readable console) or `JSON` (one JSON object per record). |
| `--log.level` | `info` | Repeatable. `<level>` sets the root level; `<logger>=<level>` sets a single logger's level. |
| `--log.sampling` | `true` | When enabled, duplicate log events are suppressed to reduce volume. |
| `--log.stdout` | `true` | When enabled, logs go to `stdout`; otherwise `stderr`. |

`--log.level` accepts both a bare level (applied to the root) and per-logger overrides, e.g.
`--log.level info --log.level deployment-reconcile=debug --log.level agency=trace`.

## Named loggers and levels

The logging factory (`pkg/logging/logger.go`) hands out **named loggers** — one per subsystem (for example
`deployment-reconcile`, `agency`, `inspector`, `integration-storage-v2`, `webhook`). Each logger is gated
independently: a record is emitted only if its logger's effective level is at or below the record's level.

The level set (`pkg/logging/level.go`), from most to least verbose, is:

```
trace < debug < info < warn < error < fatal
```

The default level is `info`. Per-logger defaults can be raised or lowered, and overrides from `--log.level`
take precedence. The full list of logger names is shown in the `--log.level` flag help.

## Record content

Every record carries a consistent set of fields, plus any structured context the call site attaches:

- `time` — the event timestamp (see [Timestamps](#timestamps)).
- `level` — the record level (`info`, `warn`, …).
- `logger` — the originating named logger.
- `message` — the formatted message.
- structured fields — key/value pairs added by the call site via `.Str(...)`, `.Fields(...)`,
  `.Err(err)` (which records an `error` field), etc. Operator records commonly include the Kubernetes
  object identity being acted on (for example `namespace` and `name`).

In `JSON` format each record is a single JSON object (machine-parseable); in `pretty` format the same
fields are rendered as a colorless, human-readable console line.

### Field enrichment

Loggers are composed as a **chain** (`pkg/logging/logger.go`): a derived logger wraps its parent and can
attach additional fields that apply to every record it emits. Global wrappers can also be registered to
stamp a field onto all records — for example the operator stamps `operator-id` when an operator ID is set
(`cmd/cmd.go`, `logging.Global().RegisterWrappers(...)`).

## Timestamps

Each record is stamped with a timestamp via zerolog's `.Timestamp()`. In `pretty` format the time is
rendered as `RFC3339Nano`; in `JSON` format it uses zerolog's configured time field format (`RFC3339`).
The timestamp is taken from the process clock at emit time; the operator does not override zerolog's
timestamp source, so the value follows the container's local time zone (RFC3339 carries the offset).

## Sampling

With `--log.sampling` enabled (the default), a sampler (`pkg/logging/sampler.go`) suppresses repeated
identical events so that hot code paths do not flood the log. Disable it to see every event.

## Runtime control

Log levels can be changed at runtime without a restart, in two ways:

- **Operator API** — a gRPC/HTTP log-level service (`pkg/api/impl/logs.go`) exposes get/set of levels,
  mapping the API `LogLevel` enum to the internal levels.
- **HTTP endpoint** — the operator serves `/log/level` on its HTTP API (see [Operator API](api.md));
  this endpoint requires authorization.

## Third-party log bridging

Logs from the Kubernetes client libraries (`k8s.io/klog`) are routed into the operator's logging through a
`klog` sink (`pkg/logging/klog.go`, `NewKLogSink`). The sink maps klog verbosity to the internal levels
(roughly: `v>6` → `trace`, `v>2` → `debug`, otherwise `info`), so client-go logs share the same format,
destination, and structured output as the operator's own records.

## Output

All logs are written to a single stream — `stdout` by default (`--log.stdout`), otherwise `stderr` — one
record per line, suitable for collection by the container runtime / a node-level log agent. The logging
package is concerned with **producing** records; collection, storage, retention, and analysis are handled
outside the operator by the cluster's logging stack.
