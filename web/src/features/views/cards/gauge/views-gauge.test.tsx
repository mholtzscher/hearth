import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";

import type { Scale } from "../../bindings/quantity";
import type { MetricData, Resolved } from "../../bindings/types";
import { parseDefinition } from "../../catalog/compatibility";
import { Gauge } from "./gauge";
import { GaugeList } from "./gauge-list";

const id = "ent_019a3e6a-4111-7000-8000-000000000701";
const at = "2026-11-06T10:00:00Z";
const metadata = {
  id,
  label: "Tree pollen",
  enabled: true,
  availability: "available",
} as const;
const pollen: Scale = {
  kind: "category",
  bands: [
    { from: 1, words: "Low", concern: "normal" },
    { from: 2, words: "Moderate", concern: "elevated" },
    { from: 3, words: "High", concern: "elevated" },
    { from: 4, words: "Very high", concern: "high" },
    { from: 5, words: "Extreme", concern: "high" },
  ],
};
const aqi: Scale = {
  kind: "continuous",
  standard: "us_aqi",
  bands: [
    { from: 0, words: "Good", concern: "normal" },
    { from: 51, words: "Moderate", concern: "elevated" },
    { from: 101, words: "Unhealthy for sensitive groups", concern: "elevated" },
    { from: 151, words: "Unhealthy", concern: "high" },
  ],
};
const ready = (
  value: number,
  scale?: Scale,
  unit_label = ""
): Resolved<MetricData> => ({
  status: "ready",
  metadata,
  data: {
    value,
    scale,
    observed_at: at,
    format: { unit_label, fraction_digits: 0 },
  },
});

const view = (props: Record<string, unknown>, type: string) => ({
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: "Outside",
  spec: { root: "card", elements: { card: { type, props } } },
});
const source = (field?: string, type = "hearth.numericsensor/v1") => ({
  kind: "entity-state",
  entity_id: id,
  entity_type: type,
  ...(field === undefined ? {} : { field }),
});

describe(Gauge, () => {
  afterEach(cleanup);

  it("says the band and the value in one sentence and draws the rest hidden", () => {
    render(<Gauge label="Tree" resource={ready(4, pollen)} />, {
      wrapper: MemoryRouter,
    });
    const card = screen.getByRole("article", { name: "Tree" });
    expect(card.textContent).toContain("Tree: Very high, Level 4 of 5");
    expect(
      within(card).getByRole("button", {
        name: "Tree scale. Use the arrow keys to read each band.",
      })
    ).toBeDefined();
    const bands = card.querySelectorAll<HTMLElement>(
      '[data-slot="gauge-band"]'
    );
    expect(bands).toHaveLength(5);
    expect([...bands].map((band) => band.dataset.current)).toStrictEqual([
      undefined,
      undefined,
      undefined,
      "true",
      undefined,
    ]);
    expect(card.querySelector('[data-slot="gauge-tick"]')).toBeNull();
  });

  it("adds a tick for a continuous value and words it with its unit", () => {
    render(<Gauge label="AQI" resource={ready(112, aqi)} />, {
      wrapper: MemoryRouter,
    });
    const card = screen.getByRole("article", { name: "AQI" });
    expect(card.querySelector('[data-slot="gauge-tick"]')).not.toBeNull();
    expect(card.textContent).toContain(
      "AQI: Unhealthy for sensitive groups, 112"
    );
  });

  it("reads the band under the keys, announces it, and closes on Escape", () => {
    render(<Gauge label="Tree" resource={ready(4, pollen)} />, {
      wrapper: MemoryRouter,
    });
    const bar = screen.getByRole("button", { name: /Tree scale/u });
    const status = screen.getByRole("status");
    expect(status.textContent).toBe("");
    fireEvent.keyDown(bar, { key: "ArrowRight" });
    expect(status.textContent).toContain("Extreme, Level 5 of 5");
    fireEvent.keyDown(bar, { key: "ArrowLeft" });
    fireEvent.keyDown(bar, { key: "ArrowLeft" });
    expect(status.textContent).toContain("High, Level 3 of 5");
    fireEvent.keyDown(bar, { key: "Escape" });
    expect(status.textContent).toBe("");
  });

  it("closes a reading whose band a shorter scale no longer has", () => {
    const { rerender } = render(
      <Gauge label="Tree" resource={ready(4, pollen)} />,
      { wrapper: MemoryRouter }
    );
    const bar = screen.getByRole("button", { name: /Tree scale/u });
    fireEvent.keyDown(bar, { key: "ArrowRight" });
    expect(screen.getByRole("status").textContent).toContain("Extreme");
    const shorter: Scale = {
      kind: "category",
      bands: pollen.bands.slice(0, 3),
    };
    rerender(<Gauge label="Tree" resource={ready(2, shorter)} />);
    expect(screen.getByRole("status").textContent).toBe("");
    expect(
      document.querySelector('[data-slot="gauge-reading-frame"]')
    ).toBeNull();
    expect(document.querySelector('[data-slot="gauge-tooltip"]')).toBeNull();
  });

  it("marks the current band in the tooltip", () => {
    render(<Gauge label="Tree" resource={ready(4, pollen)} />, {
      wrapper: MemoryRouter,
    });
    const bar = screen.getByRole("button", { name: /Tree scale/u });
    fireEvent.keyDown(bar, { key: "ArrowRight" });
    fireEvent.keyDown(bar, { key: "ArrowLeft" });
    expect(screen.getByRole("status").textContent).toBe(
      "Very high, Level 4 of 5, Now"
    );
  });

  it("shows the value and says there is no scale when the Entity declares none", () => {
    render(<Gauge label="Power" resource={ready(8, undefined, "W")} />, {
      wrapper: MemoryRouter,
    });
    const card = screen.getByRole("article", { name: "Power" });
    expect(card.textContent).toContain("Power: 8 W, no scale for this reading");
    expect(screen.queryByRole("button", { name: /scale\./u })).toBeNull();
  });

  it("keeps the last band in gray with its status when unavailable", () => {
    render(
      <Gauge
        label="Tree"
        resource={{
          ...ready(4, pollen),
          metadata: { ...metadata, availability: "unavailable" },
        }}
      />,
      { wrapper: MemoryRouter }
    );
    const card = screen.getByRole("article", { name: "Tree" });
    expect(card.textContent).toContain(
      "Tree: Very high, Level 4 of 5, Unavailable"
    );
    expect(
      card.querySelector<HTMLElement>('[data-slot="gauge-bar"]')?.dataset.state
    ).toBe("dimmed");
  });

  it("shows a dash while loading", () => {
    render(<Gauge label="Tree" resource={{ status: "loading" }} />, {
      wrapper: MemoryRouter,
    });
    const card = screen.getByRole("article", { name: "Tree" });
    expect(card.textContent).toContain("Tree: no value, Loading…");
    expect(card.querySelector('[data-slot="gauge-words"]')?.textContent).toBe(
      "—"
    );
  });
});

describe(GaugeList, () => {
  afterEach(cleanup);

  it("fills each reached band in its own tone", () => {
    render(
      <GaugeList
        title="Allergies"
        rows={[
          { key: "a", name: "Tree", resource: ready(4, pollen) },
          { key: "b", name: "AQI", resource: ready(112, aqi) },
        ]}
      />,
      { wrapper: MemoryRouter }
    );
    const card = screen.getByRole("article", { name: "Allergies" });
    expect(card.textContent).toContain("Tree: Very high, Level 4 of 5");
    const [tree] = card.querySelectorAll('[data-slot="gauge-bar"]');
    expect(
      [...tree.querySelectorAll('[data-slot="gauge-band"]')].map(
        (band) =>
          band.className.match(
            /bg-(?<fill>success|warning|destructive|gray-3)\b/u
          )?.groups?.fill
      )
    ).toStrictEqual(["success", "warning", "warning", "destructive", "gray-3"]);
  });
});

describe("Gauge catalog compatibility", () => {
  afterEach(cleanup);

  it("accepts a field that can declare a scale", () => {
    expect(parseDefinition(view({ source: source() }, "Gauge"))).not.toBeNull();
    expect(
      parseDefinition(
        view(
          {
            title: "Outside",
            rows: [
              { source: source() },
              {
                source: {
                  ...source(),
                  entity_id: "ent_019a3e6a-4111-7000-8000-000000000702",
                },
              },
            ],
          },
          "GaugeList"
        )
      )
    ).not.toBeNull();
  });

  it("rejects a field whose catalog entry has no scale", () => {
    expect(
      parseDefinition(
        view({ source: source(undefined, "hearth.temperature/v1") }, "Gauge")
      )
    ).toBeNull();
  });

  it("rejects a gauge list that repeats a reading or has too few rows", () => {
    const row = { source: source() };
    expect(
      parseDefinition(view({ title: "Outside", rows: [row, row] }, "GaugeList"))
    ).toBeNull();
    expect(
      parseDefinition(view({ title: "Outside", rows: [row] }, "GaugeList"))
    ).toBeNull();
  });
});
