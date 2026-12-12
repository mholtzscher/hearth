import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  installCollectionFetch,
  pageCursorForOffset,
  pagedCollection,
} from "../api/collection-fetch-fake.ts";
import type {
  DeviceFact,
  DeviceFactSnapshot,
  ObservationFactData,
} from "../api/device-facts.ts";
import type * as deviceFactsApi from "../api/device-facts.ts";
import { readDeviceFactSnapshot } from "../api/device-facts.ts";
import type * as natsApi from "../api/nats.ts";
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

/**
 * Names and the retained snapshot are literals inside `vi.hoisted` because
 * `vi.mock` factories run before the test module body, so they cannot read
 * module-level bindings declared below them.
 */
const fixtures = vi.hoisted(() => {
  const targetEntityId = "ent_ecowitt_weather_station_outdoor_temperature";
  const targetEntityName = "Ecowitt outdoor temperature";
  const targetDeviceId = "dev_ecowitt_weather_station";
  const targetDeviceName = "Ecowitt weather station";
  const factId = "fct_ecowitt_outdoor_temperature_applied";
  const observationId = "obs_ecowitt_outdoor_temperature_1";
  const data: ObservationFactData = {
    observation_id: observationId,
    entity_id: targetEntityId,
    disposition: "applied",
    value: 21_500,
    adapter_received_at: "2026-02-01T10:15:29.900Z",
    observed_at: "2026-02-01T10:15:29.500Z",
  };
  const snapshot: DeviceFactSnapshot = {
    facts: [
      {
        id: factId,
        family: "observation",
        variant: "applied",
        subject: `hearth.v1.core.fact.entity.${targetEntityId}.observation.applied`,
        entityId: targetEntityId,
        envelope: {
          id: factId,
          schema: "urn:hearth:schema:observation-fact:v1",
          emitted_at: "2026-02-01T10:15:30.000Z",
          correlation_id: "cor_ecowitt_weather_station",
          causation_id: observationId,
          data,
        },
        data,
        rawPayload: {
          id: factId,
          schema: "urn:hearth:schema:observation-fact:v1",
          emitted_at: "2026-02-01T10:15:30.000Z",
          correlation_id: "cor_ecowitt_weather_station",
          causation_id: observationId,
          data,
        },
        streamSequence: 12,
        brokerStoredAt: "2026-02-01T10:15:30.050Z",
        consumer: "hearth-device-facts-snapshot-test",
        deliveryCount: 1,
        deliveredBy: "snapshot",
        deliveredAt: "2026-02-01T10:15:31.000Z",
        headers: { "Nats-Msg-Id": [factId] },
        msgIdHeader: factId,
        warnings: [],
      } satisfies DeviceFact,
    ],
    consumer: "hearth-device-facts-snapshot-test",
    streamMessages: 1,
    streamFirstSequence: 12,
    streamLastSequence: 12,
    readAt: "2026-02-01T10:15:31.000Z",
    malformed: 0,
  };
  return {
    targetEntityId,
    targetEntityName,
    targetDeviceId,
    targetDeviceName,
    snapshot,
  };
});

// The snapshot transport is mocked at its module seam: these tests exercise
// pagination and rendering, not the broker.
vi.mock(import("../api/nats.ts"), () => ({
  acquireNatsConnection: vi.fn<typeof natsApi.acquireNatsConnection>(() =>
    Promise.resolve({
      // The mocked snapshot reader never accesses the broker connection.
      connection: {} as natsApi.NatsConnectionLease["connection"],
      release: () => Promise.resolve(),
    })
  ),
}));

vi.mock(import("../api/device-facts.ts"), async (importOriginal) => {
  const actual = await importOriginal<typeof deviceFactsApi>();
  return {
    ...actual,
    readDeviceFactSnapshot: vi.fn<typeof deviceFactsApi.readDeviceFactSnapshot>(
      () => Promise.resolve(fixtures.snapshot)
    ),
  };
});

/** Collection reads the fake served for one path, in order. */
const requestsForPath = (requests: string[], path: string): string[] =>
  requests.filter((url) => url.startsWith(`${path}?`));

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

describe("DeviceFactsPage entity and device enrichment", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("ignores the superseded snapshot after StrictMode starts a second attempt", async () => {
    installCollectionFetch({
      "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
      "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
    });
    const first = Promise.withResolvers<DeviceFactSnapshot>();
    const second = Promise.withResolvers<DeviceFactSnapshot>();
    const read = vi.mocked(readDeviceFactSnapshot).mockClear();
    read.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    render(
      <StrictMode>
        <HearthQueryProvider>
          <DeviceFactsPage />
        </HearthQueryProvider>
      </StrictMode>
    );
    await vi.waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    await act(async () => {
      second.resolve({ ...fixtures.snapshot, facts: [] });
      await second.promise;
    });
    await expect(
      screen.findByText(
        "No facts in view. Refresh the snapshot or enable live streaming."
      )
    ).resolves.toBeTruthy();
    await act(async () => {
      first.resolve(fixtures.snapshot);
      await first.promise;
    });
    expect(screen.queryByText(fixtures.targetEntityName)).toBeNull();
  });

  it("filters retained facts and disables observation dispositions for Entity events", async () => {
    installCollectionFetch({
      "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
      "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
    });
    render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });
    await screen.findByText(fixtures.targetEntityName);
    const family = screen.getByRole("group", { name: "Family" });
    const dispositions = screen.getByRole("group", {
      name: "Disposition (observations only)",
    });
    fireEvent.click(
      within(dispositions).getByRole("button", { name: "Unchanged" })
    );
    expect(
      within(dispositions)
        .getByRole("button", { name: "Unchanged" })
        .getAttribute("aria-pressed")
    ).toBe("true");
    expect(screen.queryByText(fixtures.targetEntityName)).toBeNull();
    fireEvent.click(
      within(family).getByRole("button", { name: "Entity events" })
    );
    for (const button of within(dispositions).getAllByRole("button")) {
      expect((button as HTMLButtonElement).disabled).toBeTruthy();
    }
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    await expect(
      screen.findByText(fixtures.targetEntityName)
    ).resolves.toBeTruthy();
    expect(
      within(family)
        .getByRole("button", { name: "All" })
        .getAttribute("aria-pressed")
    ).toBe("true");
    fireEvent.change(screen.getByRole("combobox", { name: "Row cap" }), {
      target: { value: "25" },
    });
    expect(
      (screen.getByRole("combobox", { name: "Row cap" }) as HTMLSelectElement)
        .value
    ).toBe("25");
  });

  it("names an entity and device that only appear on a later collection page", async () => {
    installCollectionFetch({
      "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
      "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
    });

    render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });

    const entityCell = await screen.findByText(fixtures.targetEntityName);
    const factRow = entityCell.closest("tr");
    if (!factRow) {
      throw new Error(
        `the fact row for ${fixtures.targetEntityId} did not render`
      );
    }

    expect(factRow.textContent).toContain(fixtures.targetDeviceName);
    expect(factRow.textContent).not.toContain("(unresolved entity)");
    // The page-2 entity type drove the rendered value, not just the name.
    expect(factRow.textContent).toContain("21500 mCel");

    const grid = screen.getByRole("grid", {
      name: "Device facts, newest first",
    });
    expect(within(grid).queryByText("(unresolved entity)")).toBeNull();
  });

  it("reads both pages to resolve an entity and device on a later collection page", async () => {
    const { requests } = installCollectionFetch({
      "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
      "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
    });

    render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });

    await screen.findByText(fixtures.targetEntityName);

    const secondPageCursor = encodeURIComponent(pageCursorForOffset(PAGE_SIZE));
    expect(requestsForPath(requests, "/v1/entities")).toStrictEqual([
      "/v1/entities?limit=200",
      `/v1/entities?limit=200&cursor=${secondPageCursor}`,
    ]);
    expect(requestsForPath(requests, "/v1/devices")).toStrictEqual([
      "/v1/devices?limit=200",
      `/v1/devices?limit=200&cursor=${secondPageCursor}`,
    ]);
  });

  it.each([null, { ...fillerEntity(0), type: {} }])(
    "keeps facts visible when a later Entity page has a malformed row %#",
    async (row) => {
      installCollectionFetch({
        "/v1/entities": pagedCollection(
          [buildEntityFixtures()[TARGET_INDEX], row],
          1
        ),
        "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
      });
      render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });
      await screen.findByText(/Enrichment is unavailable right now/u);
      expect(screen.getByText("(unresolved entity)")).not.toBeNull();
      expect(screen.queryByText(fixtures.targetEntityName)).toBeNull();
    }
  );

  it.each([null, { id: fixtures.targetDeviceId, name: {} }])(
    "keeps Entity enrichment when a Device row is malformed %#",
    async (row) => {
      installCollectionFetch({
        "/v1/entities": pagedCollection(buildEntityFixtures(), PAGE_SIZE),
        "/v1/devices": () => ({ items: [row] }),
      });
      render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });
      await screen.findByText(/Enrichment is unavailable right now/u);
      await screen.findByText(fixtures.targetEntityName);
      expect(screen.queryByText(fixtures.targetDeviceName)).toBeNull();
    }
  );

  it("shows an unresolved row and a failed-enrichment note when a cursor repeats", async () => {
    const { requests } = installCollectionFetch({
      "/v1/entities": () => ({
        items: [],
        next_cursor: pageCursorForOffset(PAGE_SIZE),
      }),
      "/v1/devices": pagedCollection(buildDeviceFixtures(), PAGE_SIZE),
    });

    render(<DeviceFactsPage />, { wrapper: HearthQueryProvider });

    // No partial map: the repeated cursor fails the read, so the id stays raw.
    await expect(
      screen.findByText(/Enrichment is unavailable right now/u)
    ).resolves.not.toBeNull();
    expect(screen.getByText("(unresolved entity)")).not.toBeNull();
    // Two reads only: the repeat is rejected, not followed forever.
    expect(requestsForPath(requests, "/v1/entities")).toHaveLength(2);
  });
});
