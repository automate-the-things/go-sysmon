# Collector — using it

> **Status: NORMATIVE** · Scope: what the collector can and cannot read on your machine · Last verified: 2026-12-27
> Conflicts with this document are defects. Fix them here first.

The collector is what reads your machine for `sysmon`, the dashboard and the
desktop app. You never run it directly, but what it can see depends on how you
run them.

## Check what it can see

```bash
sysmon doctor
```

It marks each capability `✓` (ok), `!` (degraded) or `✗` (unavailable), and
names a fix where one exists. `sysmon doctor --json` gives the status as a word.
Nothing is changed on the machine.

## What affects the readings

| You want | It needs |
|---|---|
| Disk health (SMART, NVMe wear) | Root, or the access for your kind of drive ([Show disk health](#show-disk-health)) |
| Memory module details | Read access to the SMBIOS table ([Show the memory modules](#show-the-memory-modules)) |
| DIMM temperature | The `spd5118` or `jc42` driver bound to the module's sensor; go-sysmon never loads it ([Show DIMM temperatures](#show-dimm-temperatures)) |
| NVIDIA GPU detail | The NVIDIA driver's NVML library and a build with the `nvml` tag; AMD and Intel report less |
| NPU clients of other users | Root; unprivileged, only your own processes are listed ([NPUs](architecture.md#compute-accelerators-npus)) |
| NPU compute utilisation | A driver that publishes usage statistics; `intel_vpu` does not, so on Intel it stays 0 and residency is the figure to watch |
| Drive-bay health | A BMC account, or read access to `/dev/ipmi0` ([Show drive bays](#show-drive-bays)) |
| Containers and VMs | Readable `/proc` and cgroup v2; no runtime socket needed |
| Image inventory | Access to the container runtime's API socket ([Show container images](#show-container-images)) |
| Processes of other users | `/proc` not mounted `hidepid` |

## Show disk health

Root can read every kind of drive below. To run without root, give the process
the access for the drives you have:

| Drive | Access needed |
|---|---|
| SATA or ATA, attached directly | The `disk` group **and** `CAP_SYS_RAWIO`. The group alone opens the drive, but the kernel still refuses the health command |
| NVMe | `CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE` |
| Behind a MegaRAID (PERC) controller | `CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE`. `CAP_SYS_RAWIO` is not needed |

The shipped service, `deploy/go-sysmon.service`, has the `disk` group,
`CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE`. It reads NVMe drives and drives behind a
MegaRAID controller. It leaves out `CAP_SYS_RAWIO`, so directly attached SATA and
SAS drives show the SMART status `unreadable`, with a reason that starts "refused
by the kernel". [Privileges](../deployment/architecture.md#privileges) explains
what each capability opens and what is known about this one.

A service that has a private `/dev` cannot see the drives at all. The shipped
unit sets `PrivateDevices=no` for that reason.

## Show the memory modules

Slot, size, speed, maker and part number come from
`/sys/firmware/dmi/tables/DMI`, which only root can read by default. Do one of
these:

- Run the service as root.
- Use the shipped `deploy/go-sysmon.service`. Its `CAP_DAC_OVERRIDE` covers the
  file.
- Give your own unit `AmbientCapabilities=CAP_DAC_READ_SEARCH`. This capability
  bypasses every file read permission on the host.
- Make the file readable by the service's group at boot, with a `tmpfiles.d`
  line: `z /sys/firmware/dmi/tables/DMI 0440 root <group>`.

The list is read once at startup, so restart the service afterwards. Many
virtual machines publish no such table.

## Show DIMM temperatures

go-sysmon reads the sensors the kernel exposes and never sets one up. As root:

1. Load the driver: `modprobe spd5118` for DDR5, or `modprobe jc42` for DDR3 or
   DDR4. On a kernel built with `CONFIG_SENSORS_SPD5118_DETECT=y`, `spd5118`
   then finds the modules by itself, and you are done.
2. Otherwise, instantiate the device for each module on the board's SMBus
   adapter. Find the adapter in `/sys/bus/i2c/devices/i2c-*/name` (for example
   `SMBus I801 adapter` or `SMBus PIIX4 adapter`). DDR5 modules sit at
   addresses 0x50 to 0x57, one per populated slot:

   ```sh
   echo spd5118 0x50 > /sys/bus/i2c/devices/i2c-N/new_device
   ```

   Your board's documentation says which addresses are populated. Writing to
   an address with no module can disturb other devices on the bus.
3. Make it persistent: list the module in `/etc/modules-load.d/`, and repeat
   the `new_device` writes from a boot-time unit.

The temperatures appear on the next reading. You do not need to restart
anything.

## Show drive bays

Drive bays are read from the server's management controller (BMC). There are two
ways to reach it: over the network with Redfish, or through the local IPMI
device. Redfish is tried first when it is configured.

### Over Redfish

Redfish works with `sysmon serve` only. The desktop app and the one-shot
commands use the IPMI device.

1. Create a read-only account on the BMC.
2. Put its password in a file that other users cannot read. Make it `0600`,
   owned by the service's user, or `0640 root:<service group>`. A file that other
   users can access is refused, and so is an empty one. A trailing newline is
   ignored.
3. Add the BMC to the configuration file:

   ```yaml
   bmc:
     redfish_url: https://192.0.2.5         # https only; scheme and host are used
     username: monitor
     password_file: /etc/go-sysmon/bmc-password
     ca_file: /etc/go-sysmon/bmc-ca.pem     # optional: pin the BMC's CA
     insecure_skip_verify: false            # optional, explicit opt-out
     timeout_ms: 10000                      # per request; default 10000
   ```

4. Restart the service. A change to any `bmc` key needs a restart. A new password
   in the file does not: it is read again on every poll.

Every key is described in [Drive slots](architecture.md#configuration).

**The BMC must speak TLS 1.3.** One whose firmware stops at TLS 1.2 is refused,
and no setting accepts it. Update the firmware, or read the bays over the
[local IPMI device](#over-the-local-ipmi-device) instead.

**If the BMC has a self-signed certificate,** verification fails. In order of
preference:

1. **Pin it with `ca_file`.** Export the BMC's certificate, or the CA that
   signed it, as PEM, and point `ca_file` at it. Verification stays on, and only
   that certificate is trusted.
2. **Set `insecure_skip_verify: true`.** The connection is still encrypted, but
   nothing authenticates the BMC, and the password is sent to whoever answers.

### Over the local IPMI device

1. Load the `ipmi_devintf` and `ipmi_si` modules, and list them in
   `/etc/modules-load.d/` so they stay loaded.
2. Give the service read access to `/dev/ipmi0`. The shipped
   `deploy/go-sysmon.service` already does: `PrivateDevices=no` makes the device
   visible, and `CAP_DAC_OVERRIDE` opens it. The `disk` group does not.

This works on amd64 and arm64 Linux. A host where Redfish answers needs none of
it.

## Show containers and virtual machines

```sh
sysmon containers            # table of running containers
sysmon containers --json     # machine-readable
sysmon containers --index 2  # a single container
sysmon vms                   # detail block per virtual machine
sysmon vms --json
sysmon vms --index 0
```

Add `--refresh 1` to either one to read again every second.

Below the table, `sysmon containers` prints an **Attention** block. It lists any
container that is throttled, had a process OOM-killed, has peaked at its memory
limit, is under stall pressure of 5% or more, or is swapping.

A container is listed under its main process name, not the name you gave to
`docker run`. For what cannot be seen from the host, see
[What virtualization cannot show](architecture.md#what-virtualization-cannot-show).

## Show container images

```sh
sysmon images                  # every image, largest first
sysmon images --unused         # only images no container uses
sysmon images --filter nginx   # only images whose tag or ID contains the text
sysmon images --sort created   # size (default), shared, tag, id, created or used
sysmon images --limit 10       # at most this many; 0, the default, shows all
sysmon images --json
```

The command reads once and exits; `--refresh` has no effect on it.

Images, layers and volumes come from the container runtime's API socket. Give
the process access to it with the runtime's group (for example `docker`) or, in
a container, by mounting the socket.

**Access to the socket is effectively root access to the host.** go-sysmon uses
the socket whenever it can open it, also in the server and the desktop app. To
keep it away from the runtime, do not give it that access.

The free space on the runtime's data directory is shown without the socket.

## How fresh the numbers are

Fast-changing values (CPU, memory, network, load) update every poll. GPU,
processes, sensors and containers update every fifth poll, and disks and
accelerators (NPUs) every thirtieth, so at a 1 s interval a disk's health can be
up to 30 s old. Drive bays are polled at most once a minute, and the list of
container images and their sizes at most once every five minutes.

`--refresh` on the CLI reads everything on each frame, except the drive bays and
the container images, which keep those limits.

## Troubleshooting

- **A column is blank.** It is unavailable, not zero; run `sysmon doctor`.
- **A disk shows no SMART status.** The storage view gives the reason. If access
  was refused, see [Show disk health](#show-disk-health). A drive behind a RAID
  controller has no status of its own as a volume; look at its member drives.
- **A container or VM tab is missing.** The node was found to have no container
  runtime or hypervisor. If go-sysmon could not tell, the tab stays; see
  [how that is decided](architecture.md#is-there-a-runtime-or-a-hypervisor-at-all).
- **The drive bays are unavailable.** `no BMC configured (bmc.redfish_url) and no
  IPMI device at /dev/ipmi0` means neither source is set up. See
  [Show drive bays](#show-drive-bays).
- **A rate is 0 just after the start.** A rate needs two readings. For disks, the
  second comes after 30 polls.
- **A network interface says `[UP/down]`.** It is enabled, but it has no link; a
  cable may be missing.
