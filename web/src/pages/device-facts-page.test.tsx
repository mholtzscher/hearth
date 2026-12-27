import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../api/client.ts";
import {
  installCollectionFetch,
  pagedCollection,
} from "../api/collection-fetch-fake.ts";
import { HearthQueryProvider } from "../api/query-provider.tsx";
import type { Availability, Device, Entity } from "../api/types.ts";
import DeviceFactsPage from "./device-facts-page.tsx";

/**
 * Regression coverage for the reported live case: 68 entities and 68 devices,
 * which the deployment served 50 per page, so the Ecowitt entity and the device
 * it belongs to are only on page 2. A one-page read resolves neither name and
 * renders "(unresolved entity)" -- exactly what these tests reject.
 */
const PAGE_SIZE = 50;
const COLLECTION_SIZE = 68;
/** Index of the target entity and device: the first row of page 2. */
const TARGET_INDEX = PAGE_SIZE;
const SEEN_AT = "2026-02-01T10:15:30.000Z";

const uuid = "01912345-6789-7abc-8def-0123456789ab";
const fixtures = {
  targetEntityId: `ent_${uuid}`,
  targetEntityName: "Ecowitt outdoor temperature",
  targetDeviceId: `dev_${uuid}`,
  targetDeviceName: "Ecowitt weather station",
};
const reading = {
  entity_id: fixtures.targetEntityId,
  report_id: `obs_${uuid}`,
  received_at: SEEN_AT,
  sequence: 1,
  body: { kind: "reading", disposition: "applied", value: 21_500 },
};
const occurrence = {
  ...reading,
  report_id: `evt_${uuid}`,
  body: { kind: "event", name: "pressed" },
};
const available = (source: string): Availability => ({
  status: "available",
  source,
  since: SEEN_AT,
  evidence_at: SEEN_AT,
});

/** Filler rows are Zigbee so the target is the only Ecowitt row. */
const fillerEntity = (index: number): Entity => {
  const suffix = String(index).padStart(3, "0");
  return {
    id: `ent_zigbee_filler_${suffix}`,
    device_id: `dev_zigbee_filler_${suffix}`,
    adapter_id: "adp_zigbee2mqtt",
    name: `Zigbee filler entity ${suffix}`,
    adapter_name: `Zigbee filler entity ${suffix}`,
    name_override: null,
    type: "hearth.binarysensor/v1",
    support: {},
    enabled: true,
    availability: available("adp_zigbee2mqtt"),
    state: null,
  };
};

const buildEntityFixtures = (): Entity[] => {
  const entities = Array.from({ length: COLLECTION_SIZE }, (_, index) =>
    fillerEntity(index)
  );
  entities[TARGET_INDEX] = {
    id: fixtures.targetEntityId,
    device_id: fixtures.targetDeviceId,
    adapter_id: "adp_ecowitt",
    name: fixtures.targetEntityName,
    adapter_name: fixtures.targetEntityName,
    name_override: null,
    type: "hearth.temperature/v1",
    support: {},
    enabled: true,
    availability: available("adp_ecowitt"),
    state: null,
  };
  return entities;
};

const buildDeviceFixtures = (): Device[] => {
  const devices: Device[] = Array.from(
    { length: COLLECTION_SIZE },
    (_, index) => {
      const suffix = String(index).padStart(3, "0");
      return {
        id: `dev_zigbee_filler_${suffix}`,
        kind: "zigbee",
        name: `Zigbee filler device ${suffix}`,
        adapter_name: `Zigbee filler device ${suffix}`,
        name_override: null,
      };
    }
  );
  devices[TARGET_INDEX] = {
    id: fixtures.targetDeviceId,
    kind: "ecowitt",
    name: fixtures.targetDeviceName,
    adapter_name: fixtures.targetDeviceName,
    name_override: null,
  };
  return devices;
};

const setup = async () => {
  installCollectionFetch({
    "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
    "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
  });
  const sources: Source[] = [];
  class Source extends EventTarget {
    static CLOSED = 2;
    readyState = 1;
    close = vi.fn<() => void>();
    constructor() {
      super();
      sources.push(this);
    }
    send(type: string, data?: unknown) {
      this.dispatchEvent(
        new MessageEvent(type, { data: JSON.stringify(data) })
      );
    }
  }
  vi.stubGlobal("EventSource", Source);
  const { unmount } = render(<DeviceFactsPage />, {
    wrapper: HearthQueryProvider,
  });
  const [source] = sources;
  act(() => {
    source.send("open");
    source.send("gap", { reason: "connected" });
    source.send("fact", reading);
  });
  await screen.findByText(fixtures.targetEntityName);
  return { source, sources, unmount };
};
describe(DeviceFactsPage, () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    setBaseUrl("");
  });

  it("resolves later pages and closes the stream on unmount", async () => {
    const { source, unmount } = await setup();
    const row = screen.getByRole("row", { name: /Ecowitt weather station/u });
    expect(within(row).getByText("21500 mCel")).toBeTruthy();
    fireEvent.click(row);
    expect(screen.getByText("Absent")).toBeTruthy();
    unmount();
    expect(source.close).toHaveBeenCalledOnce();
  });

  it("keeps the selected reading across overflow and process restarts", async () => {
    const { source } = await setup();
    const row = screen.getByRole("row", { name: /Ecowitt weather station/u });
    fireEvent.click(row);
    act(() => {
      source.send("gap", { reason: "overflow" });
      source.send("fact", {});
      source.send("error");
    });
    expect(screen.getByText("RECONNECTING")).toBeTruthy();
    act(() => {
      source.send("open");
      source.send("gap", { reason: "connected" });
      source.send("fact", occurrence);
    });
    expect(screen.getByText(/Segment 3 · 1 overflow/u)).toBeTruthy();
    expect(screen.getByText(/2 · 1 malformed skipped/u)).toBeTruthy();
    expect(screen.getByRole("row", { selected: true })).toBe(row);
    expect(row.tabIndex).toBe(0);
  });

  it("filters events and distinguishes a null predecessor from event details", async () => {
    const { source } = await setup();
    act(() => {
      source.send("gap", { reason: "overflow" });
      source.send("gap", { reason: "connected" });
      source.send("fact", occurrence);
    });
    fireEvent.click(screen.getByText("pressed"));
    expect(screen.queryByText("Previous value")).toBeNull();
    act(() =>
      source.send("fact", {
        ...reading,
        sequence: 2,
        body: { ...reading.body, previous_value: null },
      })
    );
    fireEvent.click(screen.getByText("3 / 2"));
    expect(screen.getByText("null")).toBeTruthy();
    fireEvent.change(screen.getByRole("searchbox"), {
      target: { value: "pressed" },
    });
    expect(screen.getAllByRole("row")).toHaveLength(2);
  });

  it("bounds arrivals, preserves counts on clear and ignores disabled sources", async () => {
    const { source } = await setup();
    act(() => {
      for (let sequence = 2; sequence <= 252; sequence += 1) {
        source.send("fact", {
          ...reading,
          sequence,
          report_id: `obs_01912345-6789-7abc-8def-${String(sequence).padStart(12, "0")}`,
        });
      }
    });
    expect(screen.getByText(/showing 50 of 250 matching/u)).toBeTruthy();
    expect(screen.getByText("1 / 252")).toBeTruthy();
    fireEvent.click(
      screen.getByRole("button", { name: "Clear live arrivals" })
    );
    expect(screen.getByText(/session: 252/u)).toBeTruthy();
    fireEvent.click(screen.getByRole("switch"));
    expect(source.close).toHaveBeenCalledOnce();
    act(() => source.send("fact", occurrence));
    expect(screen.queryByText("pressed")).toBeNull();
  });

  it("isolates re-enabled connections by base and reports closure", async () => {
    const { sources } = await setup();
    fireEvent.click(screen.getByRole("switch"));
    fireEvent.click(screen.getByRole("switch"));
    act(() => sources[1].send("fact", occurrence));
    expect(screen.getByText("pressed")).toBeTruthy();
    act(() => setBaseUrl("/other"));
    expect(sources[1].close).toHaveBeenCalledOnce();
    expect(screen.queryByText("pressed")).toBeNull();
    expect(screen.getByText(/session: 0/u)).toBeTruthy();
    sources[2].readyState = 2;
    act(() => sources[2].send("error"));
    expect(screen.getByText("CLOSED")).toBeTruthy();
  });

  it("lets an SDK agent discover a displayed fact and select it for inspection", async () => {
    await setup();
    const agent = createAgent();
    const grid = agent
      .snapshot()
      .find(({ label }) => label === "Fact selection");
    if (!grid?.items?.length) {
      throw new Error("Fact selection did not expose the live fact");
    }
    expect(grid.actions).toContain("select");
    const [fact] = grid.items;
    expect(fact.value).toBe("1");
    expect(screen.queryByRole("row", { selected: true })).toBeNull();

    const result = await agent.act({
      steps: [{ ref: grid.ref, action: "select", args: [fact.value] }],
    });
    expect(result).toMatchObject({ ok: true });
    expect(
      within(await screen.findByRole("row", { selected: true })).getByText(
        reading.report_id
      )
    ).toBeTruthy();
  });
});
