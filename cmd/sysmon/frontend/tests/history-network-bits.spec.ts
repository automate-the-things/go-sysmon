import { test, expect, type Locator, type Page } from "@playwright/test";
import { mockSnapshotFeed } from "./fixtures/mock-sse";
import { drawn, historyBody, readPlot } from "./fixtures/history";
import { openTab } from "./fixtures/tabs";
import { chartPoints, chartUnit, formatValue, unitLabel } from "../src/lib/history";

/**
 * Network history is drawn in bits per second, as the live rates are (#176).
 *
 * The server answers in bytes per second for network, disk and swap alike, so
 * the dashboard decides by the metric. What is checked is everything a reader
 * takes a unit from -- the axis, the tooltip and the accessible name -- on each
 * chart that draws a network metric, and that disk and swap keep their bytes.
 */

const RATE = "bytes_per_second";

const CATALOG = {
  enabled: true,
  metrics: [
    { key: "swap_out", label: "Swap out", unit: RATE, split_by: "" },
    { key: "disk_read", label: "Disk read", unit: RATE, split_by: "device" },
    { key: "disk_write", label: "Disk write", unit: RATE, split_by: "device" },
    { key: "net_rx", label: "Network in", unit: RATE, split_by: "interface" },
    { key: "net_tx", label: "Network out", unit: RATE, split_by: "interface" },
  ],
};

const NIC = "enp131s0";
const DISK = "nvme0n1";

/** 11.25 MB/s decimal: 90.0 Mbps drawn as bits, 10.7 MB/s drawn as bytes. */
const BYTES_PER_SECOND = 11_250_000;

/** The labels a chart painted, kept on its canvas by recordLabels. */
type LabelledCanvas = HTMLCanvasElement & { paintedLabels?: string[] };

/**
 * recordLabels keeps every string painted on a canvas. The axis labels exist
 * only as pixels, so this is the one way to read them.
 */
async function recordLabels(page: Page) {
  await page.addInitScript(() => {
    const proto = CanvasRenderingContext2D.prototype;
    const fillText = proto.fillText;
    proto.fillText = function (text: string, x: number, y: number, maxWidth?: number) {
      const canvas = this.canvas as LabelledCanvas;
      (canvas.paintedLabels ??= []).push(text);
      if (maxWidth === undefined) fillText.call(this, text, x, y);
      else fillText.call(this, text, x, y, maxWidth);
    };
  });
}

/** rateLabels is the distinct rates painted on a chart's value axis. */
async function rateLabels(chart: Locator): Promise<string[]> {
  const all = await chart
    .locator("canvas")
    .first()
    .evaluate((el) => (el as LabelledCanvas).paintedLabels ?? []);
  return [...new Set(all)].filter((l) => /(bps|B\/s)$/.test(l));
}

async function setup(page: Page) {
  await recordLabels(page);
  await mockSnapshotFeed(page);
  await page.route(/\/api\/history\/metrics$/, (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(CATALOG) })
  );
  await page.route(/\/api\/history\?/, (route) => {
    const params = new URL(route.request().url()).searchParams;
    const split = CATALOG.metrics.find((m) => m.key === params.get("metric"))?.split_by;
    const names = split === "interface" ? [NIC] : split === "device" ? [DISK] : [""];
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(
        historyBody(params, { names, unit: RATE, value: () => BYTES_PER_SECOND })
      ),
    });
  });
  await page.goto("/");
  await page.getByLabel("Date range").selectOption({ label: "Last 1 hour" });
}

/** hoverLine moves the pointer onto the line, which opens the axis tooltip. */
async function hoverLine(page: Page, chart: Locator) {
  await chart.scrollIntoViewIfNeeded();
  await drawn(chart, [0.5], () => {});
  const plot = await readPlot(chart, []);
  const box = await chart.locator("canvas").first().boundingBox();
  if (box == null) throw new Error("history chart canvas has no box");
  await page.mouse.move(box.x + (plot.left + plot.right) / 2, box.y + box.height / 2);
}

/** expectBits checks the axis and the tooltip of a network chart. */
async function expectBits(page: Page, chart: Locator) {
  await hoverLine(page, chart);
  // Round numbers of bits: the values were scaled before the axis chose its
  // ticks, not relabelled after it.
  await expect.poll(() => rateLabels(chart)).toContain("20.0 Mbps");
  const labels = await rateLabels(chart);
  expect(labels.filter((l) => !/^(0 bps|\d+0\.0 Mbps)$/.test(l))).toEqual([]);
  await expect(chart.getByText("90.0 Mbps").first()).toBeVisible();
  await expect(chart.getByText(/B\/s/)).toHaveCount(0);
}

const results = (page: Page) => page.getByRole("region", { name: "History search results" });

async function pin(page: Page, query: string, option: string) {
  await page.getByLabel("Search history").fill(query);
  await page.getByRole("option", { name: option, exact: true }).click();
}

const BITS = "History chart in bits per second";
const BYTES = "History chart in bytes per second";

test.describe("network history in bits per second", () => {
  test("an interface's chart on the Network tab", async ({ page }) => {
    await setup(page);
    await openTab(page, "Network");
    const chart = page.getByRole("img", { name: BITS });
    await expect(chart).toHaveCount(1);
    await expectBits(page, chart);
    await expect(page.getByRole("img", { name: BYTES })).toHaveCount(0);
  });

  test("the network chart on the Overview", async ({ page }) => {
    await setup(page);
    const chart = page.getByRole("img", { name: BITS });
    await expect(chart).toHaveCount(1);
    await expectBits(page, chart);
  });

  test("a network metric pinned from the history search", async ({ page }) => {
    await setup(page);
    await pin(page, NIC, `Network in \u2014 ${NIC}`);
    const chart = results(page).getByRole("img", { name: BITS });
    await expectBits(page, chart);
    await expect(results(page).getByRole("img", { name: BYTES })).toHaveCount(0);
  });

  for (const { what, query, option } of [
    { what: "swap", query: "swap out", option: "Swap out" },
    { what: "disk", query: DISK, option: `Disk read \u2014 ${DISK}` },
  ]) {
    test(`a ${what} chart stays in bytes per second`, async ({ page }) => {
      await setup(page);
      await pin(page, query, option);
      const chart = results(page).getByRole("img", { name: BYTES });
      await hoverLine(page, chart);
      await expect(chart.getByText("10.7 MB/s")).toBeVisible();
      const labels = await rateLabels(chart);
      expect(labels.length).toBeGreaterThan(1);
      expect(labels.filter((l) => !l.endsWith("B/s"))).toEqual([]);
      await expect(results(page).getByRole("img", { name: BITS })).toHaveCount(0);
    });
  }
});

test.describe("the unit a metric is drawn in", () => {
  const points = [
    { t: 0, v: 125_000 },
    { t: 1000, v: 0 },
    { t: 5000, v: 1.5 },
  ];

  test("network metrics are drawn in bits per second", () => {
    for (const metric of ["net_rx", "net_tx"]) {
      const unit = chartUnit(metric, RATE);
      expect(unit).toBe("bits_per_second");
      expect(unitLabel(unit)).toBe("bits per second");
      // Scaled by eight at the same instants, so a gap stays where it was.
      const scaled = chartPoints(metric, RATE, points);
      expect(scaled).toEqual([
        { t: 0, v: 1_000_000 },
        { t: 1000, v: 0 },
        { t: 5000, v: 12 },
      ]);
      expect(scaled.map((p) => formatValue(p.v, unit))).toEqual(["1.0 Mbps", "0 bps", "12.0 bps"]);
    }
  });

  test("disk and swap rates are drawn in bytes per second", () => {
    for (const metric of ["disk_read", "disk_write", "swap_in", "swap_out"]) {
      const unit = chartUnit(metric, RATE);
      expect(unit).toBe(RATE);
      expect(unitLabel(unit)).toBe("bytes per second");
      expect(chartPoints(metric, RATE, points)).toEqual(points);
      expect(formatValue(125_000, unit)).toBe("122.1 KB/s");
    }
  });
});
