import { cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { entityId, fixtureEntity } from "../../../../.storybook/fixtures";
import { pairedEntityResponse } from "../../../../.storybook/paired-fixtures";
import { ViewDataProvider } from "../data/provider";
import { useOutlook } from "./outlook";

const source = {
  kind: "entity-state" as const,
  entity_id: entityId(801),
  entity_type: "hearth.dailyoutlook/v1" as const,
};
const read = (entity: ReturnType<typeof fixtureEntity>) => {
  vi.spyOn(globalThis, "fetch").mockResolvedValue(
    Response.json(pairedEntityResponse(entity, entity))
  );
  return renderHook(() => useOutlook(source), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <ViewDataProvider>{children}</ViewDataProvider>
    ),
  });
};

describe(useOutlook, () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("returns series in support order with their detail names", async () => {
    const { result } = read(fixtureEntity(801));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const series = result.current.data?.series ?? [];
    expect(series.map(({ key }) => key)).toStrictEqual([
      "tree_pollen",
      "grass_pollen",
      "ragweed_pollen",
      "mold",
      "air_quality",
    ]);
    expect(series[0].detailName).toBe("Count");
    expect(series[4]).not.toHaveProperty("detailName");
  });

  it("attaches each cell's quantity, scale, and detail", async () => {
    const { result } = read(fixtureEntity(801));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const cells = result.current.data?.periods[1].cells;
    expect(cells?.tree_pollen.value).toBe(2);
    expect(cells?.tree_pollen.quantity.scale?.bands[1].words).toBe("Moderate");
    expect(cells?.tree_pollen.detail).toMatchObject({
      value: 48,
      quantity: { unit: "/m³" },
    });
    expect(cells?.air_quality).not.toHaveProperty("detail");
  });

  it("leaves absent cells absent", async () => {
    const { result } = read(fixtureEntity(801));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const day = result.current.data?.periods[3];
    expect(day?.cells).not.toHaveProperty("mold");
    expect(day?.cells.ragweed_pollen).not.toHaveProperty("detail");
    expect(Object.keys(day?.cells ?? {})).toHaveLength(4);
  });

  it("reports an Entity without State as never observed", async () => {
    const { result } = read(fixtureEntity(801, { state: null }));
    await waitFor(() => expect(result.current.status).toBe("unobserved"));
    expect(result.current.data).toBeUndefined();
  });

  it("fails the request when a value's metadata has no scale", async () => {
    const entity = fixtureEntity(801);
    const path = "/periods/0/values/tree_pollen";
    const { scale: _scale, ...unscaled } = entity.quantities?.[path] ?? {
      unit: "1",
      label: "",
      fraction_digits: 0,
    };
    const { result } = read({
      ...entity,
      quantities: { ...entity.quantities, [path]: unscaled },
    });
    await waitFor(() => expect(result.current.status).toBe("error"));
  });

  it.each(["values", "details"])(
    "fails the request when a present cell under %s lacks metadata",
    async (group) => {
      const entity = fixtureEntity(801);
      const quantities = { ...entity.quantities };
      delete quantities[`/periods/0/${group}/tree_pollen`];
      // Without metadata the paired wire read carries a bare number, which no reader accepts.
      const { result } = read({ ...entity, quantities });
      await waitFor(() => expect(result.current.status).toBe("error"));
      expect(result.current.data).toBeUndefined();
    }
  );
});
