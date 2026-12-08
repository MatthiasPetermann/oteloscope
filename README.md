<h1 align="center">oteloscope</h1>

<p align="center"><b>An oscilloscope for OpenTelemetry.</b><br>
A local OTLP receiver with a phosphor-green instrument front panel.<br>
One Go binary. No CGO. No npm. No build chain. Just <code>go build</code>.</p>

<p align="center"><a href="#status"><img alt="status: experimental" src="https://img.shields.io/badge/status-experimental-orange"></a> <img alt="Go" src="https://img.shields.io/badge/Go-1.26-00ADD8"> <img alt="CGO" src="https://img.shields.io/badge/CGO-off-brightgreen"> <img alt="license" src="https://img.shields.io/badge/license-MIT-blue"></p>

<p align="center"><img src="docs/img/overview.png" alt="oteloscope overview: seven-segment counters, activity timelines, per-service table"></p>

> **Status: experimental.** oteloscope is young, changes quickly and has had exactly one user so far. Expect rough edges, no stability promises, and databases that may need to be deleted between versions. See [Status and limitations](#status-and-limitations).

---

## Why this exists

When you develop a service locally and instrument it with OpenTelemetry, you want one simple thing: *see what it emits*. Traces, metrics and logs, right now, on your laptop.

The occasion: I am working on a project at my job and using OpenTelemetry for the first time. What annoyed me was that there is no low-threshold, local receiver with a GUI that I can simply install on my Linux machine. For me that is also a historical reason: every time I tried my first tentative experiments with OTel, I gave up again, because the cost of getting the first end-to-end slice working was never worth an uncertain payoff. I wanted that threshold to be as low as possible: one binary, started in a second.

I went looking for a receiver for exactly that, and kept running into the same walls:

- it is a full observability platform that wants containers, a database cluster and a gigabyte of RAM,
- it only runs on one operating system, or only as a Docker image,
- it can't be built from source without dragging in a large client-side toolchain: Node, a package manager, a bundler, hundreds of transitive dependencies, a build step that breaks every other month,
- or it is a hosted service, which is the opposite of "local".

What I wanted was something I can **build myself, on any platform, from a plain checkout, with the toolchain I already have**, and that I can read in an afternoon. So oteloscope follows a rule that is almost boring: *be consequently simple.*

- **Go**, standard library first.
- **htmx** for the UI. The server renders HTML; the browser swaps it in. The whole front end is one vendored 37 kB script, one CSS file and one small JS file. No framework, no bundler, no `node_modules`.
- **No CGO.** SQLite comes from a pure-Go implementation, so cross-compiling is just setting `GOOS` and `GOARCH`.
- **One static binary** with the UI embedded. Copy it, run it, delete it.

### Full circle

There is also a personal reason it looks the way it does.

Decades ago I trained as an electrician, and of all the instruments I worked with, the one that fascinated me most was the **oscilloscope**. You hook a probe to a circuit, turn a few knobs, and something invisible becomes a trace on a glowing screen: a time base, a trigger, a couple of channels, and suddenly you understand the thing you built.

Telemetry is the same idea for a different kind of circuit. The signals are no longer voltages but spans, metrics and log lines, and the "circuit" is a distributed system. The job of the instrument is unchanged: *make the invisible visible, without getting in the way.* So oteloscope borrows the vocabulary on purpose: time base knobs, channels, triggers, a patch panel, a nameplate with a serial number. Full circle. ;-)

---

## Quick start

You need Go (1.26 or newer) and `make`. Nothing else.

```sh
# in a checkout of this repository
make                 # builds ./oteloscope and ./otelsim (CGO_ENABLED=0)
./oteloscope         # GUI and OTLP/HTTP receiver on http://127.0.0.1:4318
```

Point your SDK at it:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf   # or http/json
```

Or send something by hand:

```sh
curl -H 'Content-Type: application/json' \
  -d '{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"severityText":"INFO","body":{"stringValue":"Hello, scope"}}]}]}]}' \
  http://127.0.0.1:4318/v1/logs
```

Open <http://127.0.0.1:4318> and watch the `LOG` lamp light up.

No application to instrument yet? `make demo` starts oteloscope together with **otelsim**, a small simulator of a 17-service web shop (Go, PostgreSQL, Redis, Apache Pulsar, ...) that emits all three signals, including periodic incidents. See [otelsim](#otelsim-a-demo-system-to-point-at-it).

| Flag | Environment variable | Default | Meaning |
|---|---|---|---|
| `-listen` | `OTEL_LISTEN` | `127.0.0.1:4318` | bind address of the GUI and the receiver |
| `-db` | `OTEL_DB` | per-user data directory, see below | SQLite file (WAL mode) |
| `-retain` | `OTEL_RETAIN` | `100000` | maximum spans and maximum logs kept; the oldest are dropped |
| `-log-level` | `OTEL_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

Flags override the environment. oteloscope logs to stderr with the standard library's `log/slog`.

**Where the database lives.** By default in the platform's standard per-user data location (created on first start, mode `0700`):

| Platform | Default database file |
|---|---|
| Linux, BSD | `$XDG_DATA_HOME/oteloscope/oteloscope.db`, or `~/.local/share/oteloscope/oteloscope.db` |
| macOS | `~/Library/Application Support/oteloscope/oteloscope.db` |
| Windows | `%LocalAppData%\oteloscope\oteloscope.db` |

Other targets: `make test` (runs `go test -race ./...`), `make generate` (regenerates the SQL layer, see [Project layout](#project-layout)), `make version`, `make clean`. The version shown on the nameplate comes from `git describe`.

---

## A tour of the front panel

### Traces: waterfall with self time

<img src="docs/img/trace.png" alt="Trace waterfall with self time per span and service chips">

Every trace opens as a waterfall with per-span **self time**, hotspot marking, a time crosshair, attributes, raw JSON and the logs correlated by trace ID. Traces list, search and filter by service, time window and errors.

### Metrics: consolidated series, latency heat map, exemplars

<img src="docs/img/metric.png" alt="Histogram metric with exemplar probe points and a latency heat map">

Metrics are **consolidated per series key**, so statistics stay exact even after old points are dropped. Histograms get mean, count, max and estimated P50/P95 plus a **latency heat map** (time × bucket, colour = observations). Where a data point carries an OTLP **exemplar**, a white probe point sits on the waveform, and one click opens the trace behind that measurement.

### Patchbay: the call graph as a patch panel

<img src="docs/img/patchbay.png" alt="Layered service map drawn as a patch panel, with playback transport">

The service map is derived from spans whose parent belongs to another service, and drawn as a **layered graph**: entry points on the left, data stores on the right. Cable thickness is the call count, red cables are failing paths, and dashed cables are calls back to an earlier tier (cycles, such as a message broker feeding a worker that publishes again). Hover a module to isolate its paths. The **transport bar** replays the graph in 48 time slices, so you can watch an incident roll through your system.

### Routing: plug a signal into a screen

<img src="docs/img/routing.png" alt="Routing field with cables plugged from service outputs to screens">

Every service has `TRC`, `MTR` and `LOG` outputs, and on the right there are screens. **Drag a cable** from an output to a screen and the view opens filtered to that service. Cables stay plugged (stored per browser), and they keep fixed signal colours in every theme: traces yellow, metrics blue, logs green, errors red. They are the only coloured thing in the whole UI.

### Scope: every cable becomes a channel

<img src="docs/img/scope.png" alt="Four-channel scope fed by patched cables">

Plug a cable into the **SCOPE** input and it becomes a live channel (up to eight) with its own screen and a shared time base: spans and logs as activity with the error share on top, metrics as waveforms. The channel list lives in the URL, so a scope setup is a link you can share.

### Logs: group by pattern

<img src="docs/img/logs-patterns.png" alt="Log pattern view: counts per message template">

Flip `VIEW` to `PAT` and the log stream collapses into message templates (numbers, UUIDs and hex IDs are masked): *1,204x card declined for order &lt;n&gt;* instead of 1,204 lines. A click opens the underlying records.

### TV mode: a wall display

<img src="docs/img/tv.png" alt="TV mode: big KPIs, one tile per service, live feed">

Press `v` for fullscreen: four large readouts (spans/s, error rate, logs/s, active services), one tile per service with its last five minutes, failing services highlighted and sorted first, and a live feed of warnings and errors. Built for the spare monitor next to your desk.

### Details, because details matter

<table>
<tr>
<td width="50%"><img src="docs/img/nameplate.png" alt="About dialog designed as a brushed-aluminium device nameplate"><br><sub><b>The nameplate.</b> The About dialog is a device type plate: type, serial number derived from the commit, firmware version, barcode, and a protection class of <code>IP00 · loopback by default</code>.</sub></td>
<td width="50%"><img src="docs/img/amber.png" alt="Amber phosphor theme"><br><sub><b>Phosphor switch.</b> Green (P31), amber and ice. Same UI, neutral greys plus one accent colour. Errors are white.</sub></td>
</tr>
</table>

More touches: seven-segment displays drawn as inline SVG (no web font), rotary switches with detents that are plain radio buttons styled in CSS, keys with a finger lip, screws with Phillips and slotted heads, setups **M1 to M4** that store a whole view (page, filters, time window, patched cables), a command palette (`Ctrl/Cmd+K`, every command has a three-letter code), and a status lamp row (`TRC MTR LOG FLT`) that blinks when data arrives.

---

## Under the hood

The architecture is deliberately small enough to hold in your head.

```
 your app ──OTLP/HTTP──▶  oteloscope (one process)
 (JSON or protobuf,        ├─ ingest      decode → normalise → batch
  optionally gzip)         ├─ store       SQLite (WAL, FTS5), pure Go
                           └─ web UI      Go templates + htmx, embedded
```

### Project layout

A conventional Go application layout: one `cmd/` entry point per binary, everything else private under `internal/`, dependencies pointing inwards (`web` and `store` depend on `model`, never the other way round).

```
cmd/oteloscope/        main: flags and environment, logging (slog), wiring, graceful shutdown
cmd/otelsim/           main of the demo exporter
internal/
  model/               plain data types shared by all layers (Span, LogRec, Series, Batch, ...)
  ingest/              OTLP request decoding: JSON, and the hand-written protobuf decoder
  store/               SQLite persistence
    schema.sql           the schema (applied at start, read by sqlc)
    queries/*.sql        every query, as named SQL statements
    sqlcgen/             typed Go generated from the two above (committed, do not edit)
  web/                 HTTP layer: receiver endpoint, handlers, view models, templates/ and static/ (embedded)
  appdirs/             platform data directory (XDG on Linux)
  buildinfo/           version information
  otelsim/             the demo exporter: otlp (client model), sim (trace builder), scenario/shop
sqlc.yaml              sqlc configuration
```

Change a query by editing the `.sql` file and running `make generate` (it runs sqlc at a pinned version; `make check-generated` fails if the committed code is stale).

| Part | Choice | Why |
|---|---|---|
| Language | Go, standard library first (`net/http`, `html/template`, `embed`, `flag`) | one toolchain, one binary |
| Storage | SQLite via [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite), WAL mode | pure Go, no CGO, cross-compiles to anything Go targets |
| SQL | plain `.sql` files, compiled to typed Go by [sqlc](https://sqlc.dev) | no SQL strings in Go code; the generated code is committed, so building needs no sqlc |
| Search | SQLite **FTS5** over spans, logs and metric series | prefix search over names, services, attributes and IDs without another component |
| UI | server-rendered HTML + [htmx 4](https://htmx.org), vendored | no CDN, no JS toolchain, works offline |
| Styling | one hand-written CSS file | oscilloscope look in plain CSS: `:has()`, container queries, SVG, gradients |
| Packaging | `go:embed` | templates, CSS, JS and htmx are inside the binary |

### Ingest

- Endpoints `/v1/traces`, `/v1/metrics`, `/v1/logs` over **OTLP/HTTP**, with JSON or protobuf bodies and gzip.
- The protobuf decoder is hand-written and covers a **subset** of OTLP: traces, logs and the metric types, but not every field. It is **thinly tested**: the test suite feeds it a small synthetic message, and exemplars are only verified over JSON. I have not yet checked it against payloads from real SDKs. That keeps the dependency list at zero protobuf libraries.
- **There is no gRPC receiver** (yet). Most SDKs can send `http/protobuf`; set the protocol as shown above.

### Storage and consolidation

- Everything is in one SQLite file and survives restarts, including the received-counters.
- **Metrics are consolidated per series key** (a SHA-256 over service, scope, name, unit, type, temporality and attributes). Each key has one row with count, sum, min, max, last and first/last time, updated with an upsert for every point. The last 1,000 points per series are kept for charts. For histograms, the per-interval bucket distribution is kept for the heat map.
- Counters are shown as increase and rate, gauges as min/avg/max/last, histograms with count, mean, max and P50/P95 estimated from the buckets (with reset detection for cumulative data).
- **Retention** is a cheap index probe (`id <= MAX(id) - retain`), not a recount of the window on every insert.
- **Writes are serialised** through a mutex and `BEGIN IMMEDIATE` transactions, because SQLite allows one writer and its busy handler is not fair. If the store is overloaded anyway, the receiver answers `503` with `Retry-After`, which OTLP clients retry.
- Lists, counters, lamps, timelines and the service map read **covering indexes** only and never touch the wide `attrs`/`raw` columns. The service-map query forces a join order over two indexes and is cached for five seconds.

Measured with 100,000 spans and two exporters at 150 requests per second each: no lock errors, no dropped data, pages under 0.8 s.

### The UI is mostly HTML

- Navigation, filters and history run through `hx-boost`; the server returns only the panel for htmx requests and the full layout otherwise.
- Live refresh is `hx-get` with `hx-trigger="every 3s [pollOk()]"` and `hx-swap="outerMorph"`: unchanged data replaces no DOM nodes, so there is **no flicker** and scroll position, hover and focus survive. `pollOk()` pauses while you drag, type, hover a chart or have details open.
- The lamp row polls every 2 s; the command palette searches as you type.
- The small JS file only adds what HTML can't: brushing a time window on charts, cable dragging, keyboard shortcuts, the clock and a few conveniences.
- The controls (rotary switches, key banks, latches) are real radio buttons and checkboxes styled with CSS, so filter forms also work without JavaScript, through `APPLY`.
- Assets are served with content-hash ETags; responses carry `X-Content-Type-Options`, `X-Frame-Options` and `Referrer-Policy`.

### Size and portability

| | |
|---|---|
| server | about 5,000 lines of Go, plus the SQL |
| front end | one CSS file, one small JS file, vendored htmx |
| binary | about 13 MB, static, UI included |
| dependencies | `modernc.org/sqlite` and what it needs; no protobuf, no web framework |

It cross-compiles without a C toolchain. These all build from the same checkout with `CGO_ENABLED=0`:

```sh
GOOS=darwin  GOARCH=arm64  go build ./cmd/oteloscope
GOOS=windows GOARCH=amd64  go build ./cmd/oteloscope
GOOS=linux   GOARCH=arm64  go build ./cmd/oteloscope
GOOS=freebsd GOARCH=amd64  go build ./cmd/oteloscope
```

(I develop on Linux and test the UI in Chromium and Firefox. The other targets compile, but I have not run them.)

---

## otelsim: a demo system to point at it

`otelsim` is a separate program in the same module that simulates a made-up web shop, **Nimbus Shop**, and exports **all three signals** to oteloscope over OTLP/HTTP (JSON). It uses only the standard library and has no code dependency on the receiver.

```sh
make demo                         # starts both
./otelsim -endpoint http://127.0.0.1:4318 -rate 30 -duration 2m
```

- **17 services** with replicas: storefront, gateway, auth, catalog, cart, an order service in Go, inventory, payments, fraud detection, shipping, notifications, an ETL job, an external payment provider, plus **PostgreSQL** (primary and replica), **Redis** and **Apache Pulsar** (broker, BookKeeper, subscriptions).
- Real distributed traces across all of them, with links, exceptions and errors; logs correlated to traces; metrics of all five types (gauge, sum, histogram, exponential histogram, summary), runtime metrics for Go, JVM, Python and Node.js, and exemplars on duration histograms.
- **Incidents** every few minutes: PostgreSQL lock contention, a payment-provider outage, Pulsar consumer lag, a cache stampede, and a goroutine leak.

It is a useful test bench for oteloscope itself, and a reasonable way to see what the UI does with a messy system.

---

## Status and limitations

oteloscope is **experimental**. It does what is described above, and the Go tests pass (including with `-race`), but:

- **No gRPC receiver.** OTLP/HTTP only. The protobuf decoder covers a subset of the protocol.
- **No authentication.** It binds to loopback by default. Do not expose it to a network you don't trust; `POST /clear` deletes all data.
- **Single user, local use.** Cables, setups and theme are stored per browser in `localStorage`.
- **Browser support:** tested in Chromium and Firefox on the desktop. Safari is untested, and so are real touch devices, although the layout adapts down to phone width.
- **Retention is simple** (a cap on spans and logs). Databases from older versions are migrated on start where possible, but I make no promise; if in doubt, delete the file.
- **The map needs distributed traces.** It shows nothing if only one service emits spans.
- **Things will change.** Names, URLs and the schema are not stable yet.

If you try it and something breaks, that is useful information. Open an issue.

---

## How this was built

oteloscope is a leisure project: I built it in my free time, over a weekend.

A large part of the code was written with AI assistance (Claude, driven through the [OpenCode](https://opencode.ai) agent). I think you should know that, so here is who did what.

**The idea and the blueprint are mine.** The concept (a local OpenTelemetry receiver that feels like a bench oscilloscope), the architecture and every constraint that shapes the project came from me:

- **The product:** a low-threshold, local receiver with a GUI for development, as a single static binary. OTLP/HTTP in, everything persisted, nothing to configure.
- **The technology rules:** Go with the standard library first. htmx 4 for the UI, vendored, no CDN. SQLite through a pure-Go driver, so **no CGO**, with FTS5 for search. No npm, no bundler, no client-side build chain. Assets embedded in the binary.
- **The design language:** a phosphor-green instrument front panel with seven-segment displays, rotary switches, keys with a finger lip, a nameplate for the About dialog, and a colour concept of one accent colour plus neutral greys, with errors in white.
- **The domain decisions:** the Patchbay as a service map that mirrors the real topology, with cables as call paths; routing cables that stay plugged and are coloured by signal; the scope that gives routing a real function; a separate demo exporter (`otelsim`) that simulates a complex system (Pulsar, PostgreSQL, a Go service, many more) and is built by the same Makefile.
- **The structure:** the package layout and the rule that the SQL lives in SQL files, not in Go strings.

**The AI did most of the typing.** Given that blueprint, it wrote most of the Go, HTML, CSS and JavaScript and the tests, and iterated on them: I described what I wanted, looked at the result in the browser, and steered with corrections, over many rounds. Review, direction and taste were mine. The responsibility for the result is too.

That is also why the project is labelled experimental: AI-written code needs more scrutiny than its confident tone suggests, and parts of this (the protobuf decoder, for one) have had less of it than they deserve.

---

## Third-party notices

`web/NOTICE.txt` holds the third-party licence texts. It is embedded in the binary and linked from the nameplate.

## License

MIT. See [`LICENSE`](LICENSE). © 2026 Matthias Petermann.

oteloscope stands on good work: [htmx](https://htmx.org) (0BSD), [`modernc.org/sqlite`](https://gitlab.com/cznic/sqlite) and the Go standard library (BSD-3-Clause), and SQLite itself (public domain). Their notices are in `web/NOTICE.txt`.
