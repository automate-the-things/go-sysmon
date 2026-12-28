# GUI — using it

> **Status: NORMATIVE** · Scope: the desktop app and the web dashboard · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The desktop window and the browser dashboard show the same pages, except that
the desktop app has no fleet view, no history, no alerts and no configuration to
show in the settings dialog. Use the desktop app on a workstation, and the
browser for any other machine that runs `sysmon serve`.

## Prerequisites

- Desktop: the desktop build (`bin/sysmon`) and GTK 3, WebKit2GTK and libsoup 3
  installed; `sysmon doctor` names what is missing and the install command.
- Browser: a running `sysmon serve` ([server/user.md](../server/user.md)).

## First run

```bash
sysmon                         # desktop window (needs a display)
sysmon serve --addr :8080      # then open http://localhost:8080
```

## Common tasks

- **Change the refresh rate.** Use the interval dropdown. In the browser it
  applies to everyone viewing that server. With a fleet node selected, it sets
  how often the server you are connected to refreshes its nodes; the dropdown
  shows `peers every …` when they refresh more slowly than you asked.
- **Find a subsystem.** There is a tab per area: Overview, Host, CPU, Memory,
  Storage and Network. GPU and NPU appear where the node has that hardware.
  Virtualization and Containers appear unless the node is known to have no
  hypervisor or no container runtime. The process list is on the Host tab.
- **Open a fleet node.** The Fleet tab lists the nodes. Choose one to see its
  pages, and use "Return to fleet dashboard" to come back.
- **Identify a NIC.** Each physical interface in the network panel has a line
  under its MAC and driver naming the manufacturer and model, the bus with
  its `vendor:device` identifiers, and the board maker when it differs from
  the chip's. Virtual interfaces have no such line
  ([Hardware identity](../collector/architecture.md#hardware-identity)).
- **Switch light/dark.** Use the sun and moon button. Until you choose, the page
  follows your operating system's preference when it loads.
- **See alerts.** In the browser, the bell lists the active threshold alerts, and
  a coloured dot marks each tab that has one. Thresholds are set in the config file
  ([alerts](../alerts/user.md)); the settings dialog (the gear) shows the
  configuration in force. It is read-only.
- **Look back in time.** The date-range picker appears only when the node has
  a history store configured
  ([Prometheus metrics](../prometheus-metrics/user.md)).
- **Keep the app in the tray.** Closing the window hides it while the tray icon
  runs; use **Open Monitor** in the tray menu to reopen it. The menu's **Quit**
  also hides the window, so the app keeps running until its process is ended.
  With `--no-tray`, closing quits
  ([System tray](../extensions/user.md#system-tray)).

## Reading the panels

- **Network rates are bits per second.** An interface's send and receive rates,
  and its traffic chart, use decimal bit units as links are rated (bps, Kbps,
  Mbps, Gbps, Tbps; 1 Kbps = 1000 bps). So do a VM's network in and out on the
  Virtualization tab, a node's network figure in the Fleet view, the fleet
  network total, and every network chart drawn over a date range, the ones
  pinned from the history search included. Byte totals stay in bytes (KB, MB,
  …), as do storage rates: disk, paging, and process and container I/O.
- **An unmeasured network rate reads "unknown".** A rate needs two samples. Until
  both exist, an interface's send and receive rates read "unknown", not "0 bps".
  A measured zero reads "0 bps".
- **DNS is per interface.** Each interface's card lists the resolvers configured
  for that interface, and its search domains. An interface with no resolver shows
  no DNS line.
- **Wifi link.** A wifi interface's card shows the driver's link quality
  (higher is better; the scale is the driver's), the signal level and, when the
  driver reports it, the noise floor, both in dBm. Wired interfaces show none.
  An associated interface also shows its SSID and the BSSID of its access point
  ([Wireless](../collector/architecture.md#wireless)).
- **Disk peaks.** Each disk card shows, beside the current figures, the peaks
  since the server (or the desktop app) started: utilisation, queue length, and
  read and write throughput (binary bytes per second, as disk rates are
  elsewhere). Queue length and throughput read `now / peak`. Utilisation adds
  `(peak N%)` once a peak above zero is recorded, and the used-space gauge
  carries `peak N% used`.
- **Disk identity.** The card's subtitle names the vendor and model (vendor left
  out when unreadable or already part of the model), the device size, and the
  transport (NVMe, SATA, SAS, …), then the drive type and, when known, the
  firmware, NVMe version, controller and serial number. A size, transport or
  used-space peak that could not be read says `unknown`, never 0.
- **Swap paging.** The Memory tab's Swap card, present when the host has swap,
  shows pages swapped in and out since boot, as bytes and as pages, beside occupancy: full swap that nothing
  touches is not pressure, and paging is. A host whose `/proc/vmstat` has no
  swap counters shows `unknown`.

## Troubleshooting

- **`sysmon` prints an overview instead of opening a window.** No display was
  found, or this is the server build.
- **Loader error about `libglib`/`libwebkit2gtk`.** The desktop build needs the
  GTK stack; install it or use `sysmon-server`.
- **The page keeps disconnecting, and the browser console reports a snapshot
  shape this build does not understand.** The page and the server are different
  versions. Reload the page, and make sure the server was rebuilt with the
  frontend.
- **Numbers look frozen.** Check the interval; at 60 s the page updates once a
  minute.
- **A tab or panel is missing.** It is shown only when the node has that
  hardware, runtime or history.
