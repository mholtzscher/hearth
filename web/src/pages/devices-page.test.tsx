import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { appRoutes } from "../app";

const devices = [
  { id: "dev_lamp", name: "Hall lamp", kind: "light" },
  { id: "dev_plug", name: "Office plug", kind: "plug" },
];

const stubCore = () =>
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const path = new URL(String(input), "http://localhost").pathname;
      const device = devices.find((item) => path === `/v1/devices/${item.id}`);
      if (device) {
        return Promise.resolve(
          Response.json({ ...device, entities: [], next_entity_cursor: null })
        );
      }
      if (path === "/v1/devices") {
        return Promise.resolve(Response.json({ items: devices }));
      }
      return Promise.resolve(Response.json({}));
    })
  );

describe("devices page route", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("opens the Device named in the URL", async () => {
    stubCore();
    const router = createMemoryRouter(appRoutes, {
      initialEntries: ["/devices/dev_plug"],
    });
    render(<RouterProvider router={router} />);
    await expect(
      screen.findByRole("heading", { name: "Device detail" })
    ).resolves.toBeTruthy();
    await expect(
      screen.findByText(/dev_plug · kind=plug/u)
    ).resolves.toBeTruthy();
    expect(screen.queryByText(/dev_lamp · kind/u)).toBeNull();
  });

  it("puts the selected Device in the URL", async () => {
    stubCore();
    const router = createMemoryRouter(appRoutes, {
      initialEntries: ["/devices"],
    });
    render(<RouterProvider router={router} />);
    fireEvent.click(await screen.findByRole("button", { name: "Hall lamp" }));
    await expect(
      screen.findByText(/dev_lamp · kind=light/u)
    ).resolves.toBeTruthy();
    expect(router.state.location.pathname).toBe("/devices/dev_lamp");
  });

  it("exposes each Device as a named SDK action that opens its route", async () => {
    stubCore();
    const router = createMemoryRouter(appRoutes, {
      initialEntries: ["/devices"],
    });
    render(<RouterProvider router={router} />);
    await screen.findByRole("button", { name: "Office plug" });
    const agent = createAgent();
    expect(agent.snapshot().map(({ label }) => label)).toStrictEqual(
      expect.arrayContaining(["Hall lamp", "Office plug"])
    );
    const result = await agent.act({
      steps: [{ ref: "Office plug", action: "press" }],
    });
    expect(result).toMatchObject({ ok: true });
    await screen.findByText(/dev_plug · kind=plug/u);
    expect(router.state.location.pathname).toBe("/devices/dev_plug");
  });
});
