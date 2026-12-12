import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import {
  createMemoryRouter,
  MemoryRouter,
  Route,
  RouterProvider,
  Routes,
} from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { pairedEntityResponse } from "../../../.storybook/paired-fixtures";
import { setBaseUrl } from "../../api/client.ts";
import { HearthQueryProvider } from "../../api/query-provider.tsx";
import DevicesPage from "../../pages/devices-page.tsx";
import EntitiesPage from "../../pages/entities-page.tsx";
import EntityDetailPage from "../../pages/entity-detail-page.tsx";
import NameEditor from "./name-editor.tsx";

type FetchInit = RequestInit & { headers: Record<string, string> };
type FetchCall = [url: string, init: FetchInit];
type FetchMock = (...args: FetchCall) => Promise<Response>;
const naming = {
  name: "Adapter lamp",
  adapter_name: "Adapter lamp",
  name_override: null,
};
const response = (body: unknown, status = 200) =>
  Response.json(body, { status });
const rename = (value: string) => {
  fireEvent.click(screen.getByRole("button", { name: "Rename" }));
  fireEvent.change(screen.getByLabelText("Display name"), {
    target: { value },
  });
};

describe(NameEditor, () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.unstubAllGlobals();
  });

  it("cancels without HTTP and retains a rejected draft across refresh", async () => {
    const fetch = vi
      .fn<FetchMock>()
      .mockResolvedValueOnce(response({ detail: "Invalid name" }, 400));
    vi.stubGlobal("fetch", fetch);
    const updated = vi.fn<Parameters<typeof NameEditor>[0]["onUpdated"]>();
    const view = render(
      <NameEditor
        objectId="dev_a"
        kind="device"
        metadata={naming}
        onUpdated={updated}
      />
    );
    expect(
      (
        screen.getByRole("button", {
          name: "Reset to Adapter name",
        }) as HTMLButtonElement
      ).disabled
    ).toBeTruthy();
    rename("Cancelled");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(fetch).not.toHaveBeenCalled();
    rename("😀".repeat(128));
    expect(screen.getByText(/128 code points\./u)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Invalid name");
    view.rerender(
      <NameEditor
        objectId="dev_a"
        kind="device"
        metadata={{ ...naming, name: "Refreshed" }}
        onUpdated={updated}
      />
    );
    expect(
      (screen.getByLabelText("Display name") as HTMLInputElement).value
    ).toBe("😀".repeat(128));
  });

  it("retries a rejected draft and saves it", async () => {
    const fetch = vi
      .fn<FetchMock>()
      .mockResolvedValueOnce(response({ detail: "Invalid name" }, 400))
      .mockResolvedValueOnce(
        response({
          ...naming,
          name: "😀".repeat(128),
          name_override: "😀".repeat(128),
        })
      );
    vi.stubGlobal("fetch", fetch);
    const updated = vi.fn<Parameters<typeof NameEditor>[0]["onUpdated"]>();
    render(
      <NameEditor
        objectId="dev_a"
        kind="device"
        metadata={naming}
        onUpdated={updated}
      />
    );
    rename("😀".repeat(128));
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Invalid name");
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    await waitFor(() => expect(updated).toHaveBeenCalledOnce());
    expect(fetch.mock.calls[1][0]).toBe("/v1/devices/dev_a");
    expect(JSON.parse(fetch.mock.calls[1][1].body as string)).toStrictEqual({
      name_override: "😀".repeat(128),
    });
    expect(fetch.mock.calls[1][1].headers["content-type"]).toBe(
      "application/merge-patch+json"
    );
  });

  it.each(["network", "invalid JSON", "missing metadata"])(
    "retains the draft when a rename is unconfirmed: %s",
    async (failure) => {
      const fetch = vi.fn<FetchMock>();
      if (failure === "network") {
        fetch.mockRejectedValueOnce(new TypeError("Disconnected"));
      } else {
        fetch.mockResolvedValueOnce(
          failure === "invalid JSON" ? new Response("<html>") : response({})
        );
      }
      vi.stubGlobal("fetch", fetch);
      const updated = vi.fn<Parameters<typeof NameEditor>[0]["onUpdated"]>();
      render(
        <NameEditor
          objectId="dev_a"
          kind="device"
          metadata={naming}
          onUpdated={updated}
        />
      );
      rename("Kitchen");
      fireEvent.click(screen.getByRole("button", { name: "Save name" }));
      const alert = await screen.findByRole("alert");
      expect(alert.textContent).toBe(
        "Hearth could not confirm the name change. Refresh to check the current name."
      );
      const input = screen.getByLabelText<HTMLInputElement>("Display name");
      expect(input.value).toBe("Kitchen");
      expect(updated).not.toHaveBeenCalled();
      expect(fetch).toHaveBeenCalledOnce();
    }
  );

  it("resets to the Adapter name", async () => {
    const fetch = vi.fn<FetchMock>().mockResolvedValueOnce(
      response({
        ...naming,
        name: "Latest Adapter",
        adapter_name: "Latest Adapter",
      })
    );
    vi.stubGlobal("fetch", fetch);
    const updated = vi.fn<Parameters<typeof NameEditor>[0]["onUpdated"]>();
    render(
      <NameEditor
        objectId="dev_a"
        kind="device"
        metadata={{ ...naming, name_override: "Pinned" }}
        onUpdated={updated}
      />
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Reset to Adapter name" })
    );
    await waitFor(() => expect(updated).toHaveBeenCalledOnce());
    expect(JSON.parse(fetch.mock.calls[0][1].body as string)).toStrictEqual({
      name_override: null,
    });
    expect(fetch.mock.calls[0][1].headers["content-type"]).toBe(
      "application/merge-patch+json"
    );
    expect(updated.mock.calls[0][0].name).toBe("Latest Adapter");
  });

  it.each(
    ["id", "kind", "server"].flatMap((scope) =>
      [200, 500].map((status) => ({ scope, status }))
    )
  )(
    "protects the new draft from a pending $status response after switching $scope away and back",
    async ({ scope, status }) => {
      const { promise, resolve } = Promise.withResolvers<Response>();
      vi.stubGlobal(
        "fetch",
        vi.fn<FetchMock>(() => promise)
      );
      const updated = vi.fn<Parameters<typeof NameEditor>[0]["onUpdated"]>();
      const props = {
        objectId: "same",
        kind: "device" as const,
        metadata: naming,
        onUpdated: updated,
      };
      const view = render(<NameEditor {...props} />);
      rename("Old request");
      fireEvent.click(screen.getByRole("button", { name: "Save name" }));
      expect(
        (screen.getByRole("button", { name: "Saving…" }) as HTMLButtonElement)
          .disabled
      ).toBeTruthy();
      if (scope === "server") {
        act(() => setBaseUrl("http://other"));
        act(() => setBaseUrl(""));
      } else {
        view.rerender(
          <NameEditor
            {...props}
            {...(scope === "id"
              ? { objectId: "other" }
              : { kind: "entity" as const })}
          />
        );
        view.rerender(<NameEditor {...props} />);
      }
      rename("New draft");
      await act(() => {
        resolve(
          response(
            {
              ...naming,
              name: "Old request",
              name_override: "Old request",
              detail: "Old failure",
            },
            status
          )
        );
        return Promise.resolve();
      });
      expect(updated).toHaveBeenCalledTimes(status === 200 ? 1 : 0);
      expect(
        (screen.getByLabelText("Display name") as HTMLInputElement).value
      ).toBe("New draft");
      expect(screen.queryByRole("alert")).toBeNull();
    }
  );

  it("reconciles a late Device rename without replacing a new draft", async () => {
    const { promise, resolve } = Promise.withResolvers<Response>();
    let device = { ...naming, id: "dev_a", kind: "light" };
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchMock>((url, init) => {
        if (init?.method === "PATCH") {
          return promise;
        }
        if (url.includes("/v1/devices/")) {
          return Promise.resolve(
            response({
              ...device,
              id: url.includes("dev_b") ? "dev_b" : "dev_a",
              kind: "light",
              entities: [],
            })
          );
        }
        return Promise.resolve(
          response({
            items: [
              device,
              { ...naming, name: "Other lamp", id: "dev_b", kind: "light" },
            ],
          })
        );
      })
    );
    render(
      <MemoryRouter initialEntries={["/devices"]}>
        <Routes>
          <Route path="/devices/:deviceId?" element={<DevicesPage />} />
        </Routes>
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Adapter lamp" })
    );
    await screen.findByRole("button", { name: "Rename" });
    rename("Old rename");
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    fireEvent.click(screen.getByRole("button", { name: "Other lamp" }));
    await screen.findByRole("button", { name: "Rename" });
    fireEvent.click(screen.getByRole("button", { name: "Adapter lamp" }));
    await screen.findByRole("button", { name: "Rename" });
    rename("Current draft");
    device = { ...device, name: "Old rename" };
    resolve(response({ ...device, name_override: "Old rename" }));
    await screen.findByRole("button", { name: "Old rename" });
    await screen.findByText("Display name: Old rename");
    expect(
      (screen.getByLabelText("Display name") as HTMLInputElement).value
    ).toBe("Current draft");
    expect(screen.queryByText("Name saved.")).toBeNull();
  });

  const entity = {
    ...naming,
    id: "ent_a",
    name: "Power",
    adapter_name: "Power",
    device_id: "dev_a",
    adapter_id: "adp_a",
    type: "hearth.power/v1",
    support: {},
    enabled: false,
    state: null,
    availability: {
      status: "unavailable",
      source: "adapter",
      since: "now",
      evidence_at: "now",
    },
  };

  it("Device detail merges PATCH metadata, preserves Entities while refetching and preserves drafts on refresh", async () => {
    const stale = Promise.withResolvers<Response>();
    const original = { ...naming, id: "dev_a", kind: "light" };
    let saved = false;
    let detailReads = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchMock>((url, init) => {
        if (init?.method === "PATCH") {
          saved = true;
          return Promise.resolve(
            response({
              ...naming,
              id: "dev_a",
              kind: "light",
              name: "Kitchen",
              name_override: "Kitchen",
            })
          );
        }
        if (url.includes("/dev_a?")) {
          detailReads += 1;
          if (detailReads === 2) {
            return stale.promise;
          }
          if (detailReads > 2) {
            return Promise.withResolvers<Response>().promise;
          }
          return Promise.resolve(
            response({
              ...naming,
              id: "dev_a",
              kind: "light",
              entities: [entity],
            })
          );
        }
        return Promise.resolve(
          response({
            items: [{ ...original, name: saved ? "Kitchen" : original.name }],
          })
        );
      })
    );
    render(
      <MemoryRouter initialEntries={["/devices"]}>
        <Routes>
          <Route path="/devices/:deviceId?" element={<DevicesPage />} />
        </Routes>
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Adapter lamp" })
    );
    await screen.findByRole("button", { name: "Rename" });
    rename("Kitchen");
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() => expect(detailReads).toBe(2));
    expect(
      (screen.getByLabelText("Display name") as HTMLInputElement).value
    ).toBe("Kitchen");
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    await screen.findByRole("button", { name: "Kitchen" });
    await act(async () => {
      stale.resolve(response({ ...original, entities: [] }));
      await stale.promise;
    });
    await screen.findByText("Display name: Kitchen");
    expect(screen.getByRole("link", { name: "Power" })).toBeTruthy();
    expect(screen.queryByText("No entities on this device.")).toBeNull();
  });

  it("Entity detail updates its heading from PATCH while disabled/offline and refreshes without losing a draft", async () => {
    let reads = 0;
    const fetch = vi.fn<FetchMock>((url, init) => {
      if (init?.method === "PATCH") {
        return Promise.resolve(
          response({
            ...entity,
            name: "Reading room",
            name_override: "Reading room",
          })
        );
      }
      if (url === "/v1/entities/ent_a") {
        reads += 1;
        if (reads > 2) {
          return Promise.withResolvers<Response>().promise;
        }
        return Promise.resolve(response(pairedEntityResponse(entity, entity)));
      }
      return Promise.resolve(response({ items: [] }));
    });
    vi.stubGlobal("fetch", fetch);
    render(
      <MemoryRouter initialEntries={["/entities/ent_a"]}>
        <Routes>
          <Route path="/entities/:entityId" element={<EntityDetailPage />} />
        </Routes>
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    await screen.findByRole("button", { name: "Rename" });
    rename("Reading room");
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() => expect(reads).toBe(2));
    expect(
      (screen.getByLabelText("Display name") as HTMLInputElement).value
    ).toBe("Reading room");
    fireEvent.click(screen.getByRole("button", { name: "Save name" }));
    await screen.findByRole("heading", { name: "Reading room" });
    const patch = fetch.mock.calls.find((call) => call[1]?.method === "PATCH");
    if (!patch) {
      throw new Error("Expected a PATCH request");
    }
    expect(patch[0]).toBe("/v1/entities/ent_a");
    expect(JSON.parse(patch[1].body as string)).toStrictEqual({
      name_override: "Reading room",
    });
    expect(new Headers(patch[1].headers).get("content-type")).toBe(
      "application/merge-patch+json"
    );
    expect(
      screen
        .getByRole("switch", { name: "Enabled" })
        .getAttribute("aria-checked")
    ).toBe("false");
  });

  it("refreshes the Entity list when enablement settles after navigation", async () => {
    const patch = Promise.withResolvers<Response>();
    let current = entity;
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchMock>((url, init) => {
        if (init.method === "PATCH") {
          return patch.promise;
        }
        if (url === "/v1/entities/ent_a") {
          return Promise.resolve(
            response(pairedEntityResponse(entity, entity))
          );
        }
        return Promise.resolve(
          response({ items: url.startsWith("/v1/entities?") ? [current] : [] })
        );
      })
    );
    const router = createMemoryRouter(
      [
        { path: "/entities/:entityId", element: <EntityDetailPage /> },
        { path: "/entities", element: <EntitiesPage /> },
      ],
      { initialEntries: ["/entities/ent_a"] }
    );
    render(<RouterProvider router={router} />, {
      wrapper: HearthQueryProvider,
    });
    fireEvent.click(await screen.findByRole("switch", { name: "Enabled" }));
    await act(() => router.navigate("/entities"));
    await screen.findByRole("cell", { name: "no" });
    current = { ...entity, enabled: true };
    patch.resolve(response(current));
    await expect(
      screen.findByRole("cell", { name: "yes" })
    ).resolves.toBeTruthy();
  });

  it("reconciles enablement with the Entity list and parent despite a late read", async () => {
    const stale = Promise.withResolvers<Response>();
    const device = { ...naming, id: "dev_a", kind: "light" };
    let current = entity;
    let reads = 0;
    let patches = 0;
    let signal: AbortSignal | null | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchMock>((url, init) => {
        if (init.method === "PATCH") {
          patches += 1;
          current = { ...entity, enabled: true };
          return Promise.resolve(response(current));
        }
        if (url === "/v1/entities/ent_a") {
          reads += 1;
          if (reads === 2) {
            ({ signal } = init);
            return stale.promise;
          }
          return Promise.resolve(
            response(pairedEntityResponse(current, current))
          );
        }
        if (url.startsWith("/v1/devices/dev_a?")) {
          return Promise.resolve(response({ ...device, entities: [current] }));
        }
        if (url.startsWith("/v1/entities?")) {
          return Promise.resolve(response({ items: [current] }));
        }
        return Promise.resolve(response({ items: [] }));
      })
    );
    render(
      <MemoryRouter initialEntries={["/devices/dev_a/ent_a"]}>
        <Routes>
          <Route
            path="/devices/:deviceId/:entityId"
            element={
              <>
                <EntityDetailPage />
                <DevicesPage />
                <EntitiesPage />
              </>
            }
          />
        </Routes>
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() =>
      expect(screen.getAllByRole("cell", { name: "no" })).toHaveLength(2)
    );
    fireEvent.click(screen.getAllByRole("button", { name: "Refresh" })[0]);
    await waitFor(() => expect(reads).toBe(2));
    const toggle = screen.getByRole("switch", { name: "Enabled" });
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(screen.getAllByRole("cell", { name: "yes" })).toHaveLength(2)
    );
    expect(signal?.aborted).toBeTruthy();
    await act(async () => {
      stale.resolve(response(pairedEntityResponse(entity, entity)));
      await stale.promise;
      window.dispatchEvent(new Event("online"));
    });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    expect(reads).toBe(3);
    expect(patches).toBe(1);
  });

  it("Entity enablement uses merge patch without adding a content type to reads", async () => {
    const enabledEntity = { ...entity, enabled: true };
    const fetch = vi.fn<FetchMock>((url, init) => {
      if (init?.method === "PATCH") {
        return Promise.resolve(response({ ...enabledEntity, enabled: false }));
      }
      if (url === "/v1/entities/ent_a") {
        return Promise.resolve(
          response(pairedEntityResponse(enabledEntity, enabledEntity))
        );
      }
      return Promise.resolve(response({ items: [] }));
    });
    vi.stubGlobal("fetch", fetch);
    render(
      <MemoryRouter initialEntries={["/entities/ent_a"]}>
        <Routes>
          <Route path="/entities/:entityId" element={<EntityDetailPage />} />
        </Routes>
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    fireEvent.click(await screen.findByRole("switch", { name: "Enabled" }));
    await waitFor(() =>
      expect(
        fetch.mock.calls.some((call) => call[1]?.method === "PATCH")
      ).toBeTruthy()
    );
    const patch = fetch.mock.calls.find((call) => call[1]?.method === "PATCH");
    if (!patch) {
      throw new Error("Expected a PATCH request");
    }
    expect(JSON.parse(patch[1].body as string)).toStrictEqual({
      enabled: false,
    });
    expect(new Headers(patch[1].headers).get("content-type")).toBe(
      "application/merge-patch+json"
    );
    const read = fetch.mock.calls.find(
      (call) => call[0] === "/v1/entities/ent_a" && call[1]?.method !== "PATCH"
    );
    if (!read) {
      throw new Error("Expected an Entity read");
    }
    expect(new Headers(read[1].headers).has("content-type")).toBeFalsy();
  });
});
