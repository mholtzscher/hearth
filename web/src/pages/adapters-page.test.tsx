import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../api/client";
import { HearthQueryProvider } from "../api/query-provider";
import type { AdapterRuntime } from "../api/types";
import AdaptersPage from "./adapters-page";

const health = {
  status: "healthy",
  source: "runtime",
  since: "2026-01-01T00:00:00Z",
  evidence_at: "2026-01-01T00:00:00Z",
};

describe("adapters", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.restoreAllMocks();
  });

  it("keeps details and the current history page through a failed refresh and retries", async () => {
    const detail = "/v1/adapters/kitchen";
    const first = `${detail}/health/history?limit=50`;
    const second = `${first}&cursor=older%2F%2B`;
    const adapter = { id: "kitchen", health };
    const transition = { status: "healthy", observed_at: health.since };
    const failure = Promise.withResolvers<number>();
    let phase = "initial";
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async (url) => {
        if (url === "/v1/adapters?limit=50") {
          return Response.json({ items: [adapter] });
        }
        if (url === first) {
          return Response.json({ items: [], next_cursor: "older/+" });
        }
        if (phase === "refresh") {
          return new Response(null, { status: await failure.promise });
        }
        if (url === detail) {
          return Response.json({
            id: adapter.id,
            health: { ...health, source: `${phase} details` },
          });
        }
        if (url === second) {
          return Response.json({
            items: [{ ...transition, source: `${phase} history` }],
          });
        }
        throw new Error("Unexpected adapter request");
      });
    render(<AdaptersPage />, { wrapper: HearthQueryProvider });
    fireEvent.click(await screen.findByRole("button", { name: "kitchen" }));
    fireEvent.click(await screen.findByRole("button", { name: "Next page" }));
    await screen.findByText("initial history");

    phase = "refresh";
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
      await Promise.resolve();
    });
    expect(screen.getAllByText(/^initial (?:details|history)$/u)).toHaveLength(
      2
    );
    failure.resolve(502);
    await screen.findByText(/Adapter details not refreshed/u);
    await screen.findByText(/Health history not refreshed/u);
    expect(screen.getAllByText(/^initial (?:details|history)$/u)).toHaveLength(
      2
    );

    phase = "updated";
    fireEvent.click(
      screen.getByRole("button", { name: "Retry adapter details" })
    );
    await screen.findByText("updated details");
    screen.getByText("initial history");
    fireEvent.click(
      screen.getByRole("button", { name: "Retry health history" })
    );
    await screen.findByText("updated history");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(/not refreshed/u)).toBeNull();
    const list = "/v1/adapters?limit=50";
    expect(fetch.mock.calls.map(([url]) => url).toSorted()).toStrictEqual(
      [
        list,
        detail,
        first,
        second,
        list,
        detail,
        second,
        detail,
        second,
      ].toSorted()
    );
  });

  it("shows the active runtime and its activation time in detail", async () => {
    const runtime: AdapterRuntime = {
      id: "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
      status: "online",
      software_name: "hearth-simulator",
      software_version: "1.2.3",
      claimed_at: "2025-12-31T23:59:58Z",
    };
    const adapter = { id: "kitchen", health: { ...health, runtime } };
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [adapter] }))
      .mockResolvedValueOnce(Response.json(adapter))
      .mockResolvedValueOnce(Response.json({ items: [] }));
    render(<AdaptersPage />, { wrapper: HearthQueryProvider });
    fireEvent.click(await screen.findByRole("button", { name: "kitchen" }));
    const runtimeLabel = await screen.findByText("Runtime");
    expect(runtimeLabel.nextElementSibling).toBe(screen.getByText(runtime.id));
    expect(screen.getByText("Status").nextElementSibling).toBe(
      screen.getByText(runtime.status)
    );
    expect(screen.getByText("Software").nextElementSibling).toBe(
      screen.getByText("hearth-simulator 1.2.3")
    );
    expect(screen.getByText("Activated").nextElementSibling).toBe(
      screen.getByText(runtime.claimed_at)
    );
  });

  it("exposes a named SDK action that opens the adapter's history", async () => {
    const adapter = { id: "kitchen", health };
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [adapter] }))
      .mockResolvedValueOnce(Response.json(adapter))
      .mockResolvedValueOnce(Response.json({ items: [] }));
    render(<AdaptersPage />, { wrapper: HearthQueryProvider });
    await screen.findByRole("button", { name: "kitchen" });
    const agent = createAgent();
    expect(agent.snapshot().map(({ label }) => label)).toContain("kitchen");
    const result = await agent.act({
      steps: [{ ref: "kitchen", action: "press" }],
    });
    expect(result).toMatchObject({ ok: true });
    await screen.findByRole("table", { name: "Adapter health history" });
  });

  it("drops the adapter selection and pagination on a Core switch", async () => {
    const adapter = { id: "second", health };
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(Response.json({ items: [], next_cursor: "a/+" }))
      .mockResolvedValueOnce(Response.json({ items: [adapter] }))
      .mockResolvedValueOnce(Response.json(adapter))
      .mockResolvedValueOnce(Response.json({ items: [] }))
      .mockResolvedValueOnce(Response.json({ items: [{ id: "new", health }] }));
    render(<AdaptersPage />, { wrapper: HearthQueryProvider });
    fireEvent.click(await screen.findByRole("button", { name: "Next page" }));
    fireEvent.click(await screen.findByRole("button", { name: "second" }));
    await screen.findByRole("table", { name: "Adapter health history" });
    act(() => setBaseUrl("https://other.test"));
    expect(screen.queryByRole("table")).toBeNull();
    await screen.findByRole("button", { name: "new" });
    expect(fetch.mock.calls.map(([url]) => url)).toStrictEqual([
      "/v1/adapters?limit=50",
      "/v1/adapters?limit=50&cursor=a%2F%2B",
      "/v1/adapters/second",
      "/v1/adapters/second/health/history?limit=50",
      "https://other.test/v1/adapters?limit=50",
    ]);
  });
});
