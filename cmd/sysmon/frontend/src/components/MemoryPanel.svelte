<!--
  Copyright (c) 2026 Jeremy Hahn
  Copyright (c) 2026 Automate The Things, LLC

  This file is part of go-sysmon.

  go-sysmon is dual-licensed:

  1. GNU Affero General Public License v3.0 (AGPL-3.0)
     See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html

  2. Commercial License
     Contact licensing@automatethethings.com for commercial licensing options.
-->

<script lang="ts">

  import { history } from "$stores/history.svelte";  import GaugeChart from "./GaugeChart.svelte";
  import MetricChart from "./MetricChart.svelte";
  import StatCard from "./StatCard.svelte";
  import AlertBanner from "./AlertBanner.svelte";
  import { alertBorderClass } from "$lib/alerts";
  import {
    formatBytes,
    formatPercent,
    usageProgressColor,
    usageColor,
  } from "$lib/format";
  import { monitor } from "$stores/monitor.svelte";
  import type { MemoryBreakdown } from "$lib/types";


  // Every heading below says which window it is drawing. With a range
  // applied that is no longer 60 seconds, and a specific wrong answer reads
  // worse than none.
  const windowLabel = $derived(history.windowLabel);
  const snapshot = $derived(monitor.snapshot);
  const memHistory = $derived(monitor.memHistory);

  const mem = $derived(snapshot?.memory ?? null);

  // Memory alerts are host-wide, so they are split by resource rather than by
  // device: anything tagged "swap" belongs on the swap card, the rest on RAM.
  const memoryAlerts = $derived(monitor.alertsFor("memory"));
  const swapAlerts = $derived(memoryAlerts.filter((a) => a.resource === "swap"));
  const ramAlerts = $derived(memoryAlerts.filter((a) => a.resource !== "swap"));

  // The paging counters, or null when they were not read. They need a page
  // size to become bytes, so a missing one is as unknown as a missing counter.
  const paging = $derived(
    mem != null && mem.swap_counters_available === true && mem.page_size_bytes > 0
      ? {
          inPages: mem.swap_in_pages,
          outPages: mem.swap_out_pages,
          inBytes: mem.swap_in_pages * mem.page_size_bytes,
          outBytes: mem.swap_out_pages * mem.page_size_bytes,
        }
      : null
  );

  // Total RAM as one bar. The segments come from the server's breakdown
  // (types.MemoryInfo.ComputeBreakdown), the same formula the exported gauges
  // use, so the dashboard only places them and never computes them again.
  // The ARC has a segment only where the host has one: absent is no segment,
  // not a zero one.
  interface Segment {
    key: string;
    metric: string;
    label: string;
    bytes: number;
    color: string;
    /** Given back under memory pressure, so drawn lighter than what is held. */
    reclaimable: boolean;
  }

  function segmentsOf(b: MemoryBreakdown | null | undefined): Segment[] {
    if (b == null) return [];
    const out: Segment[] = [
      { key: "applications", metric: "memory_applications", label: "Applications",
        bytes: b.applications_bytes, color: "#f97316", reclaimable: false },
    ];
    if (b.arc_bytes != null) {
      out.push({ key: "arc", metric: "memory_arc", label: "ZFS ARC",
        bytes: b.arc_bytes, color: "#a78bfa", reclaimable: true });
    }
    out.push(
      { key: "page_cache", metric: "memory_page_cache", label: "Page cache and buffers",
        bytes: b.page_cache_bytes, color: "#38bdf8", reclaimable: true },
      { key: "slab_reclaimable", metric: "memory_slab_reclaimable", label: "Reclaimable slab",
        bytes: b.slab_reclaimable_bytes, color: "#2dd4bf", reclaimable: true },
      { key: "free", metric: "memory_free", label: "Free",
        bytes: b.free_bytes, color: "#64748b", reclaimable: false },
    );
    return out;
  }

  const segments = $derived(segmentsOf(mem?.breakdown));
  // The segments sum to total RAM; dividing by their sum keeps the bar full
  // even from a reading whose total was taken a moment apart.
  const segmentTotal = $derived(segments.reduce((sum, s) => sum + s.bytes, 0));
  const share = (bytes: number) => (segmentTotal > 0 ? (bytes / segmentTotal) * 100 : 0);

  // The stacked chart: one series per segment, from the rolling breakdowns.
  const breakdownHistory = $derived(monitor.memBreakdownHistory);
  const segmentSeries = $derived(
    segments.map((s) => ({
      label: s.label,
      color: s.color,
      formatter: (v: number) => formatBytes(v),
      data: breakdownHistory.map((b) => {
        if (b == null) return null;
        const v = segmentsOf(b).find((x) => x.key === s.key)?.bytes;
        return v ?? null;
      }),
    }))
  );
  const segmentMetrics = $derived(segments.map((s) => s.metric));

  const totalDimmCapacity = $derived(
    mem?.dimms != null && mem.dimms.length > 0
      ? mem.dimms.reduce((sum, d) => sum + d.size_bytes, 0)
      : 0
  );
</script>

<div class="space-y-4">
  {#if mem != null}
    <AlertBanner alerts={memoryAlerts} title="Memory Alert" />

    <!-- Summary gauges + stat cards -->
    <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <div class="card bg-base-200 shadow-sm {alertBorderClass(ramAlerts)}">
        <div class="card-body p-4 items-center">
          <h3 class="card-title text-sm text-base-content/70">RAM Usage</h3>
          <GaugeChart value={mem.used_percent} label="RAM" height="180px" />
        </div>
      </div>

      <div class="card bg-base-200 shadow-sm lg:col-span-2">
        <div class="card-body p-4">
          <h3 class="card-title text-sm text-base-content/70 mb-2">
            Memory Usage ({windowLabel})
          </h3>
          <MetricChart
            metrics={["memory"]}
            series={[
              {
                label: "Used %",
                data: memHistory,
                color: "#38bdf8",
                formatter: (v) => `${v.toFixed(1)}%`,
              },
            ]}
            height="160px"
            showXAxis
          />
        </div>
      </div>
    </div>

    <!-- Stat cards row -->
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
      <StatCard
        label="Total"
        value={formatBytes(mem.total_bytes)}
        colorClass="text-base-content"
      />
      <StatCard
        label="Used"
        value={formatBytes(mem.used_bytes)}
        colorClass={usageColor(mem.used_percent)}
        sub={formatPercent(mem.used_percent)}
      />
      <StatCard
        label="Available"
        value={formatBytes(mem.available_bytes)}
        colorClass="text-success"
      />
      <StatCard
        label="Free"
        value={formatBytes(mem.free_bytes)}
        colorClass="text-base-content/70"
      />
    </div>

    <!-- Total RAM as one bar, each byte counted once -->
    {#if segments.length > 0}
      <div class="card bg-base-200 shadow-sm {alertBorderClass(ramAlerts)}">
        <div class="card-body p-4">
          <div class="flex items-baseline justify-between mb-2">
            <h3 class="card-title text-sm text-base-content/70">Total RAM</h3>
            <span class="text-sm text-base-content/70">
              <span
                class="font-semibold {usageColor(mem.used_percent)}"
                data-testid="memory-used-percent">{formatPercent(mem.used_percent)}</span>
              used
            </span>
          </div>
          <div
            class="flex w-full h-4 rounded overflow-hidden bg-base-300"
            data-testid="memory-bar"
            role="img"
            aria-label="Total RAM: {segments
              .map((s) => `${s.label} ${formatBytes(s.bytes)}`)
              .join(', ')}"
          >
            {#each segments as s (s.key)}
              <div
                data-segment={s.key}
                data-reclaimable={s.reclaimable ? "true" : "false"}
                style:width="{share(s.bytes)}%"
                style:background-color={s.color}
                style:opacity={s.reclaimable ? 0.6 : 1}
                title="{s.label}: {formatBytes(s.bytes)}"
              ></div>
            {/each}
          </div>
          <ul
            class="flex flex-wrap gap-x-4 gap-y-1 mt-2 text-xs text-base-content/70"
            data-testid="memory-bar-legend"
          >
            {#each segments as s (s.key)}
              <li class="flex items-center gap-1">
                <span
                  class="inline-block w-2.5 h-2.5 rounded-sm"
                  style:background-color={s.color}
                  style:opacity={s.reclaimable ? 0.6 : 1}
                ></span>
                {s.label}{s.reclaimable ? " (reclaimable)" : ""}:
                {formatBytes(s.bytes)} ({formatPercent(share(s.bytes))})
              </li>
            {/each}
          </ul>
          <p class="text-xs text-base-content/60 mt-1">
            The kernel gives back the reclaimable parts under memory pressure.
            The used percent counts the ZFS ARC above its floor as available.
            {#if mem.kernel_available_bytes > 0}
              Kernel MemAvailable: {formatBytes(mem.kernel_available_bytes)}.
            {/if}
          </p>
        </div>
      </div>

      <div class="card bg-base-200 shadow-sm">
        <div class="card-body p-4">
          <h3 class="card-title text-sm text-base-content/70 mb-2">
            Memory Composition ({windowLabel})
          </h3>
          <MetricChart
            metrics={segmentMetrics}
            series={segmentSeries}
            height="160px"
            showXAxis
            stacked
          />
        </div>
      </div>
    {/if}

    <!-- Buffers / cached / slab breakdown -->
    <div class="card bg-base-200 shadow-sm">
      <div class="card-body p-4">
        <h3 class="card-title text-sm text-base-content/70 mb-3">
          Buffers / Cache Breakdown
        </h3>
        <div class="space-y-3">
          {#each [
            { label: "Buffers", bytes: mem.buffers_bytes, color: "progress-info" },
            { label: "Cached", bytes: mem.cached_bytes, color: "progress-primary" },
            { label: "Shared", bytes: mem.shared_bytes, color: "progress-secondary" },
            { label: "Slab", bytes: mem.slab_bytes, color: "progress-accent" },
          ] as item (item.label)}
            {#if item.bytes > 0}
              <div class="space-y-1">
                <div class="flex justify-between text-xs text-base-content/70">
                  <span>{item.label}</span>
                  <span>
                    {formatBytes(item.bytes)}
                    ({formatPercent((item.bytes / mem.total_bytes) * 100)})
                  </span>
                </div>
                <progress
                  class="progress w-full h-2 {item.color}"
                  value={(item.bytes / mem.total_bytes) * 100}
                  max="100"
                ></progress>
              </div>
            {/if}
          {/each}
        </div>
      </div>
    </div>

    <!-- Swap -->
    {#if mem.swap_total_bytes > 0}
      <div class="card bg-base-200 shadow-sm {alertBorderClass(swapAlerts)}">
        <div class="card-body p-4">
          <h3 class="card-title text-sm text-base-content/70 mb-3">Swap</h3>
          <div class="space-y-2">
            <div class="flex justify-between text-xs text-base-content/70">
              <span>Swap Used</span>
              <span class="{usageColor(mem.swap_percent)} font-medium">
                {formatBytes(mem.swap_used_bytes)} / {formatBytes(mem.swap_total_bytes)}
                ({formatPercent(mem.swap_percent)})
              </span>
            </div>
            <progress
              class="progress w-full h-3 {usageProgressColor(mem.swap_percent)}"
              value={mem.swap_percent}
              max="100"
            ></progress>
            <p class="text-xs text-base-content/60">
              Free: {formatBytes(mem.swap_free_bytes)}
            </p>
            <!-- Occupancy above says nothing about whether the host is paging.
                 These are cumulative since boot. Zero is also what a host that
                 never paged reports, so an unread counter shows as unknown. -->
            <p class="text-xs text-base-content/60" data-testid="swap-paging">
              {#if paging != null}
                Paged since boot: {formatBytes(paging.inBytes)} in / {formatBytes(paging.outBytes)} out
                ({paging.inPages} / {paging.outPages} pages)
              {:else}
                Paged since boot: unknown
              {/if}
            </p>
          </div>
        </div>
      </div>
    {/if}

    <!-- DIMM table -->
    {#if mem.dimms != null && mem.dimms.length > 0}
      <div class="card bg-base-200 shadow-sm">
        <div class="card-body p-4">
          <div class="flex items-center justify-between mb-3">
            <h3 class="card-title text-sm text-base-content/70">
              Memory Modules (DIMMs)
            </h3>
            {#if totalDimmCapacity > 0}
              <span class="text-xs text-base-content/60">
                Total capacity: <span class="font-semibold text-base-content">
                  {formatBytes(totalDimmCapacity)}
                </span>
              </span>
            {/if}
          </div>
          <div class="overflow-x-auto">
            <table class="table table-xs table-zebra">
              <thead>
                <tr>
                  <th>Location</th>
                  <th>Bank</th>
                  <th>Size</th>
                  <th>Type</th>
                  <th>Speed</th>
                  <th>Conf. Speed</th>
                  <th>Data / Total Width</th>
                  <th>Rank</th>
                  <th>Voltage</th>
                  <th>Temp</th>
                  <th>Form Factor</th>
                  <th>Manufacturer</th>
                  <th>Part Number</th>
                </tr>
              </thead>
              <tbody>
                {#each mem.dimms as dimm (dimm.location)}
                  <tr>
                    <td class="font-mono text-xs">{dimm.location}</td>
                    <td class="text-xs text-base-content/70">{dimm.bank_locator || "—"}</td>
                    <td>{formatBytes(dimm.size_bytes)}</td>
                    <td>{dimm.type}</td>
                    <td>
                      {#if dimm.speed_mts > 0}
                        {dimm.speed_mts} MT/s
                      {:else}
                        —
                      {/if}
                    </td>
                    <td>
                      {#if dimm.configured_speed_mts > 0}
                        {dimm.configured_speed_mts} MT/s
                      {:else}
                        —
                      {/if}
                    </td>
                    <td class="font-mono text-xs">
                      {#if dimm.data_width_bits > 0 || dimm.total_width_bits > 0}
                        {dimm.data_width_bits} / {dimm.total_width_bits} bits
                      {:else}
                        —
                      {/if}
                    </td>
                    <td>
                      {#if dimm.rank > 0}
                        {dimm.rank}
                      {:else}
                        —
                      {/if}
                    </td>
                    <td class="font-mono text-xs">
                      {#if dimm.configured_voltage > 0}
                        {dimm.configured_voltage.toFixed(1)}V
                      {:else}
                        —
                      {/if}
                    </td>
                    <td>
                      {#if dimm.temperature > 0}
                        <span class="{dimm.temperature >= 85 ? 'text-error' : dimm.temperature >= 70 ? 'text-warning' : 'text-success'} font-semibold">
                          {dimm.temperature.toFixed(0)}°C
                        </span>
                      {:else if !mem.temp_sensor_detected}
                        <span class="tooltip tooltip-left" data-tip="No DIMM thermal sensor detected. Ensure jc42 (DDR3/DDR4) or spd5118 (DDR5) kernel modules are loaded. DDR5 may require CONFIG_SENSORS_SPD5118_DETECT=y.">
                          <span class="badge badge-ghost badge-xs gap-1 text-base-content/60">
                            No sensor
                          </span>
                        </span>
                      {:else}
                        —
                      {/if}
                    </td>
                    <td>{dimm.form_factor}</td>
                    <td>{dimm.manufacturer}</td>
                    <td class="font-mono text-xs">{dimm.part_number}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    {/if}
  {:else}
    <div class="flex justify-center items-center h-32">
      <span class="loading loading-spinner loading-md text-primary"></span>
    </div>
  {/if}
</div>
