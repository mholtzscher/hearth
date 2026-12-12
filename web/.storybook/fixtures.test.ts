import { setupServer } from "msw/node";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { Entity } from "../src/api/types";
import { graphHousehold } from "./automation-graph-fixtures";
import { createEntities, deviceId, entityId, fixtureEntity } from "./fixtures";
import { createCoreHandlers } from "./msw-handlers";

describe(createEntities, () => {
  it("isolates nested support, scale bands and media State across households", () => {
    const first = createEntities();
    const second = createEntities();
    const original = structuredClone(second);
    const pollen = first.find((entity) => entity.id === entityId(701));
    const band = pollen?.quantities?.[""].scale?.bands[0];
    const track = first.find((entity) => entity.id === entityId(601))?.state
      ?.value;
    if (!(pollen && band && track)) {
      throw new Error("Missing pollen or media fixture");
    }
    const support = pollen.support.state as { scale: { bands: unknown[] } };
    support.scale.bands.pop();
    band.words = "Changed";
    Object.assign(track, { volume_percent: 0 });
    expect(second).toStrictEqual(original);
    expect(createEntities()).toStrictEqual(original);
  });
});

const request = async (path: string, body?: unknown) => {
  const response = await fetch(
    new URL(`/v1/${path}`, window.location.href),
    body === undefined
      ? undefined
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }
  );
  expect(response.status).toBe(200);
  return response.json();
};

describe(createCoreHandlers, () => {
  const server = setupServer();
  beforeEach(() => {
    server.listen({ onUnhandledRequest: "error" });
  });
  afterEach(() => server.close());

  it("keeps Commands and caller-owned overrides local to one household", async () => {
    const device = {
      id: deviceId(90),
      kind: "device",
      name: "Spare plug",
      adapter_name: "Spare plug",
      name_override: null,
    };
    const plug = fixtureEntity(4, { device_id: device.id });
    const overrides = { entities: [plug], extraDevices: [device] };
    const first = createCoreHandlers(overrides);
    const second = createCoreHandlers(overrides);
    device.name = "Renamed";
    plug.availability.status = "unavailable";
    const path = `entities/${plug.id}`;
    server.resetHandlers(...first);
    const receipt = await request(`${path}/commands`, {
      operation: "set",
      parameters: { value: true },
    });
    expect(receipt).toMatchObject({ status: "satisfied" });
    await expect(request(path)).resolves.toMatchObject({
      availability: { status: "available" },
      state: {
        canonical: true,
        display: true,
        observation_id: receipt.observation_id,
      },
    });
    expect(plug.state).toMatchObject({ value: false });
    server.resetHandlers(...second);
    await expect(request(path)).resolves.toMatchObject({
      state: { canonical: false, display: false },
    });
    await expect(request(`devices/${device.id}`)).resolves.toMatchObject({
      name: "Spare plug",
      entities: [{ id: plug.id, state: { value: false } }],
    });
  });

  it("derives a new Entity without changing its source or the next household", async () => {
    const id = entityId(901);
    server.resetHandlers(
      ...createCoreHandlers({
        entities: (entity) => {
          const spare = entity(4);
          spare.availability.status = "unavailable";
          return [{ ...spare, id }];
        },
      })
    );
    await expect(request(`entities/${id}`)).resolves.toMatchObject({
      availability: { status: "unavailable" },
    });
    await expect(request(`entities/${entityId(4)}`)).resolves.toMatchObject({
      availability: { status: "available" },
    });
    server.resetHandlers(...createCoreHandlers());
    const { items }: { items: Entity[] } = await request("entities");
    expect(items.map((entity) => entity.id)).not.toContain(id);
  });

  it("resolves every default Entity through its Device", async () => {
    server.resetHandlers(...createCoreHandlers());
    const { items }: { items: Entity[] } = await request("entities");
    const ids = new Set(items.map((entity) => entity.device_id));
    expect(ids).toContain(deviceId(5));
    await Promise.all(
      [...ids].map(async (id) => {
        const children = items.filter((entity) => entity.device_id === id);
        await expect(request(`devices/${id}`)).resolves.toMatchObject({
          id,
          entities: children,
        });
      })
    );
  });

  it("scopes the graph's overlapping IDs to its household", async () => {
    const path = `entities/${entityId(701)}`;
    server.resetHandlers(...createCoreHandlers(graphHousehold.core));
    await expect(request(path)).resolves.toMatchObject({
      name: "Motion",
      device_id: deviceId(701),
    });
    await expect(request(`devices/${deviceId(701)}`)).resolves.toMatchObject({
      name: "Porch sensor",
    });
    server.resetHandlers(...createCoreHandlers());
    await expect(request(path)).resolves.toMatchObject({
      name: "Tree pollen",
      device_id: deviceId(5),
    });
  });

  it.each([
    [15, "", "Cel", 21.5, "mCel", 21_500],
    [501, "/current_temperature", "[degF]", 68, "mCel", 20_000],
    [501, "/target_temperature_low", "[degF]", 69.8, "mCel", 21_000],
    [501, "/target_temperature_high", "[degF]", 76, "mCel", 24_444],
    [501, "/current_humidity", "%", 54, "%", 54],
  ] as const)(
    "pairs State and history for Entity %i field '%s'",
    async (id, field, unit, shown, canonicalUnit, value) => {
      server.resetHandlers(...createCoreHandlers());
      const path = `entities/${entityId(id)}`;
      const { state } = await request(path);
      const key = field.slice(1);
      expect(key ? state.display[key] : state.display).toMatchObject({
        unit,
        value: shown,
      });
      expect(key ? state.canonical[key] : state.canonical).toStrictEqual({
        unit: canonicalUnit,
        value,
      });
      const { buckets } = await request(`${path}/state/history`, {
        select_field: field,
        range: { from: "2026-11-09T03:00:00Z", to: "2026-11-09T10:00:00Z" },
        result: { kind: "summary", bucket: { duration: "5m0s" } },
      });
      expect(buckets[0]).toMatchObject({
        display: { unit, metrics: { mean: shown } },
        canonical: {
          unit: canonicalUnit,
          metrics: { mean: value },
        },
      });
      const gap = { min: null, mean: null, max: null };
      expect(buckets[70]).toMatchObject({
        display: { metrics: gap },
        canonical: { metrics: gap },
      });
    }
  );
});
