# Embedding the server and the collectors

> **Status: REFERENCE** · Last verified: 2026-12-23
> As-built guide to using `pkg/server` and `pkg/collector` from another Go program.

go-sysmon is a library as well as a binary. An application can collect the
host itself, serve the dashboard's API from its own process, or both. The
pieces are the ones `sysmon serve` wires together:

| Package | Role |
|---|---|
| `pkg/collector` | Reads the host. `SystemCollector.Snapshot` returns one `types.Snapshot` |
| `pkg/monitor` | Polls a `monitor.Snapshotter` on an interval and publishes the latest reading to every reader |
| `pkg/server` | Serves the published reading over HTTP: the API, the event stream and, when given assets, the dashboard |

`pkg/server` never reads the host itself. Every response comes from the
monitor ([architecture](architecture.md#every-response-is-the-poll-the-monitor-last-published)),
so the program decides what a snapshot is by choosing the `Snapshotter`.

`test/integration/server/embed_test.go` and `test/integration/library/` run
these shapes against a real host.

## A monitor over the host

`monitor.New` takes anything with `Snapshot() (*types.Snapshot, error)`. The
collector returns a value and takes a context, so a small adapter connects the
two:

```go
type hostSnapshotter struct{ sc *collector.SystemCollector }

func (h hostSnapshotter) Snapshot() (*types.Snapshot, error) {
	snap, err := h.sc.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	return &snap, nil
}
```

`collector.NewSystemCollector` takes the `*slog.Logger` the collectors report
through. The monitor polls at the interval it is given until `Stop`.

## Mounting the server on your own router

`*server.Server` is an `http.Handler`. An application that owns its listener,
its TLS and its routes mounts it like any other handler and never calls
`Start`. Build the server before starting the monitor, so no reading is
published before the server has decorated it with its build and alert fields.

```go
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"time"

	"github.com/jeremyhahn/go-sysmon/pkg/collector"
	"github.com/jeremyhahn/go-sysmon/pkg/monitor"
	"github.com/jeremyhahn/go-sysmon/pkg/server"
	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

type hostSnapshotter struct{ sc *collector.SystemCollector }

func (h hostSnapshotter) Snapshot() (*types.Snapshot, error) {
	snap, err := h.sc.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func main() {
	sc := collector.NewSystemCollector(slog.Default())
	mon, err := monitor.New(hostSnapshotter{sc: sc}, time.Second)
	if err != nil {
		log.Fatal(err)
	}

	// No address: this server is only ever used as a handler.
	// nil assets serves the API without the dashboard.
	srv := server.New(mon, "", nil)

	if err := mon.Start(); err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := mon.Stop(); err != nil {
			log.Print(err)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/sysmon/", http.StripPrefix("/sysmon", srv))
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", mux))
}
```

`/sysmon/api/snapshot` then answers with the latest reading. The prefix is
stripped because the server routes at its own root; the dashboard's URLs are
relative, so it works under any prefix
([deployment](deployment.md#under-a-sub-path)).

Every response carries the [security headers](architecture.md#security-headers).
`server.Config.SecurityHeaders` replaces or removes them, starting from
`server.DefaultSecurityHeaders()`. HSTS is sent when the request reached the
handler over TLS, so an application that terminates TLS itself gets it with no
setting.

## Letting the server listen

`server.NewWithConfig` takes an address, TLS and the rest of `server.Config`
and returns an error for a configuration it cannot serve. `Listen` binds and
returns the address, which is how a program that asks for port 0 learns its
port; `Start` serves until `Stop`, and returns nil after a graceful stop.

```go
srv, err := server.NewWithConfig(server.Config{
	Monitor: mon,
	Addr:    "127.0.0.1:0",
})
if err != nil {
	return err
}
addr, err := srv.Listen()
if err != nil {
	return err
}
log.Printf("serving on %s", addr)

done := make(chan error, 1)
go func() { done <- srv.Start() }()

// On shutdown: stop the monitor first, so open event streams end,
// then stop the server.
_ = mon.Stop()
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
if err := srv.Stop(ctx); err != nil {
	return err
}
return <-done
```

Stopping the monitor first matters: an event stream never ends by itself, and
the monitor's stop is what tells each stream to send `bye` and return
([architecture](architecture.md#shutdown)).

`server.Config.TLS` takes a PEM pair, a `*tls.Config`, or a
`GetConfigForClient` hook resolved per handshake; the choices are described
under [TLS](architecture.md#tls). `srv.UsesTLS()` reports whether the server
will speak TLS.

## What an embedded server does not do

- It reads no configuration file and watches nothing. The application passes
  what it wants in `server.Config`, including `Config.Config` for alert
  thresholds.
- It does not start or stop the monitor. The application owns both lifetimes.
- It authenticates no request
  ([access control](architecture.md#a-word-on-access-control)). An application
  that mounts it decides who can reach the prefix.
