# Desktop extensions — using them

> **Status: NORMATIVE** · Scope: the Cinnamon panel applet and the system tray icon · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Two ways to keep the metrics on your desktop without a window open:

- [Cinnamon applet](#cinnamon-applet): gauges on the Cinnamon panel, fed by a
  running `sysmon serve`.
- [System tray](#system-tray): a notification-area icon that comes with the
  desktop app.

## Cinnamon applet

Per-core bars and gauges on the Cinnamon panel, with the full data set one click
away.

### Requirements

- Cinnamon 5.4 through 6.4
- A running server: `sysmon serve`. The applet connects over plain HTTP.

### Install and remove

```bash
make install-extension-cinnamon
```

That copies the applet to
`~/.local/share/cinnamon/applets/sysmon-go@sysmon/`. Then right-click the panel,
choose Applets, find "System Monitor (go-sysmon)" and add it.

To remove it:

```bash
make uninstall-extension-cinnamon
```

### On the panel

- CPU: one thin vertical bar per core
- Memory: a single wider bar
- Disk: aggregate usage across all disks
- Network: throughput as compact text

Bars are green under 50%, yellow under 80% and red from 80%. A row of thin bars
shows at a glance whether load is spread or pinned to one core, which an average
cannot.

### In the popup

Click the applet to open one collapsible section per subsystem:

| Section         | What is in it                                                        |
|-----------------|----------------------------------------------------------------------|
| Host            | Hostname, OS, kernel, uptime, board and BIOS                         |
| CPU             | Model, topology, cache, load average, per-core usage/frequency/temp, flags |
| GPU             | Per device: driver, utilisation, memory, thermals, power, perf state  |
| NPU             | Per accelerator: driver, state, powered-up residency, compute utilisation, clients, clocks, thermals, per-engine busy |
| Memory          | Used/free/buffers/cached/slab, swap, and per-DIMM part numbers and speeds |
| Disks           | Per device: identity, filesystem usage, I/O rates and totals, queue depth, utilisation, peaks, SMART and NVMe health, partitions |
| Network         | Per interface: kind, state, addresses, MTU, DNS, throughput, counters, errors, drops, bridge/bond membership, wireless details |
| Sensors         | Core temperatures, package power, thermal zones, fans, throttle counts |
| Processes       | State counts and the ten busiest processes                            |
| Virtualisation  | Runtime details, containers, virtual machines, capability notes       |

A missing text field, count, temperature or duration shows `-`. A missing size,
rate, percentage, power reading, or CPU or NPU frequency shows zero, the same as a
measured zero. The CPU average counts a core with no usage reading as 0%, so it
can read lower than the dashboard's.

The last item, **Open full dashboard**, starts the `sysmon` desktop app, which
must be on your `PATH`.

### Settings

Right-click the applet and choose Configure.

| Setting         | Type       | Default          | What it does                    |
|-----------------|------------|------------------|---------------------------------|
| Server address  | text       | `localhost:8080` | Where the sysmon server is; changing it reconnects |
| Update interval | dropdown   | 1 second         | Poll rate: 500 ms, 1, 5, 10, 15 or 30 s, or 1 min |
| Show CPU        | toggle     | on               | Per-core bars                   |
| Show memory     | toggle     | on               | Memory bar                      |
| Show network    | toggle     | on               | Throughput text                 |
| Show disk       | toggle     | on               | Disk usage bar                  |

Changing the update interval changes it for every client connected to that
server, not just this applet: one poll loop serves them all.

Cinnamon keeps these settings in
`~/.config/cinnamon/spices/sysmon-go@sysmon/sysmon-go@sysmon.json`. A panel can
hold one instance of the applet.

### When the server goes away

The applet reconnects on its own after a server restart, a suspend or a network
drop. It waits a few seconds at first and longer after each failure, up to 30
seconds. If the server stopped deliberately, the applet says "Server stopped"
and keeps trying.

If the applet does not load at all, look for a script error in
`~/.xsession-errors`.

## System tray

Live metrics in the notification area, and a way back to the window after you
have closed it. The desktop app starts the icon with the window.

### The menu

| Item          | Content                          | Example                            |
|---------------|----------------------------------|------------------------------------|
| CPU           | Average across all cores         | `CPU:  42.3%`                      |
| RAM           | Used / total, with percent       | `RAM:  12.4 GB / 31.2 GB (39.7%)`  |
| Swap          | Used / total, with percent       | `Swap: 0 B / 8.0 GB (0.0%)`        |
| Load          | 1m / 5m / 15m                    | `Load: 1.23 / 0.98 / 0.87`         |
| GPU           | Utilisation and memory, per GPU  | `GPU0: 65.0%  mem 43.2%`           |

The items read `--` until the first reading arrives. CPU then reads `-` until a
core's usage has been measured, which takes a second reading. GPU rows appear
only when the machine reports a GPU.

Below the load are **Open Monitor**, which brings the window back, and
**Quit**. GPU rows come after **Quit**.

### Closing the window

With the tray running, closing the window hides it and the tray keeps updating.
**Quit** in the tray menu ends the app, whether the window is shown or hidden.
Without the tray, closing the window quits the app.

### Turn it off

```bash
sysmon --no-tray
```

To build the app without the tray, use `make build WITH_SYSTRAY=0`.
