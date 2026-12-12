import { onlineManager } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { fixtureEntity } from "../../.storybook/fixtures";
import { pairedEntityResponse } from "../../.storybook/paired-fixtures";
import { HearthQueryProvider } from "../api/query-provider.tsx";
import EntityDetailPage from "./entity-detail-page";

const renderEntity = (entityId: string) => {
  render(
    <MemoryRouter initialEntries={[`/entities/${entityId}`]}>
      <Routes>
        <Route path="/entities/:entityId" element={<EntityDetailPage />} />
      </Routes>
    </MemoryRouter>,
    { wrapper: HearthQueryProvider }
  );
};

const brightnessEntity = {
  id: "ent_brightness",
  type: "hearth.brightness/v1",
  name: "Lamp brightness",
  device_id: "dev_lamp",
  adapter_id: "zwavejs",
  enabled: true,
  support: { state: {}, operations: { set: {} } },
  quantities: { "": { unit: "%", label: "%", fraction_digits: 0 } },
  availability: {
    status: "available",
    source: "adapter",
    since: "2026-11-04T12:00:00Z",
  },
  state: {
    value: 51,
    observation_id: "obs_level",
    observed_at: "2026-11-04T12:00:00Z",
  },
};

const mountBrightness = () => {
  const fetchMock = vi.fn<typeof fetch>((input) => {
    const path = new URL(String(input), "http://localhost").pathname;
    if (path.endsWith("/state/history")) {
      return Promise.resolve(
        Response.json({
          items: [
            {
              observation_id: "obs_level",
              value: 51,
              disposition: "applied",
              observed_at: "2026-11-04T12:00:00Z",
              adapter_received_at: "2026-11-04T12:00:00Z",
            },
          ],
        })
      );
    }
    return Promise.resolve(
      Response.json(
        path === "/v1/entities/ent_brightness"
          ? pairedEntityResponse(brightnessEntity, brightnessEntity)
          : { items: [], next_cursor: null }
      )
    );
  });
  vi.stubGlobal("fetch", fetchMock);
  renderEntity("ent_brightness");
  return fetchMock;
};

const lockEntity = (operations: object) => ({
  id: "ent_lock",
  type: "hearth.lock/v1",
  name: "Door lock",
  device_id: "dev_door",
  adapter_id: "test",
  enabled: true,
  support: { state: {}, operations },
  availability: {
    status: "available",
    source: "adapter",
    since: "2026-11-04T12:00:00Z",
  },
  state: {
    value: "locked",
    observation_id: "obs_lock",
    observed_at: "2026-11-04T12:00:00Z",
  },
});

const mountLock = (operations: object) => {
  const entity = lockEntity(operations);
  const fetchMock = vi.fn<typeof fetch>((input) => {
    const path = new URL(String(input), "http://localhost").pathname;
    return Promise.resolve(
      Response.json(
        path === "/v1/entities/ent_lock"
          ? pairedEntityResponse(entity, entity)
          : { items: [], next_cursor: null }
      )
    );
  });
  vi.stubGlobal("fetch", fetchMock);
  renderEntity("ent_lock");
  return fetchMock;
};

const isReadOnlyRequest = ([, init]: [RequestInfo | URL, RequestInit?]) =>
  !init?.method || init.method === "GET";

describe(EntityDetailPage, () => {
  afterEach(() => {
    cleanup();
    onlineManager.setOnline(true);
    vi.unstubAllGlobals();
  });

  it("restarts filtered State history and retains the page on refresh failure", async () => {
    const pages: [string | null, string | null][] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input) => {
        const { pathname, searchParams } = new URL(
          String(input),
          "http://localhost"
        );
        if (pathname === "/v1/entities/ent_brightness") {
          return Promise.resolve(
            Response.json(
              pairedEntityResponse(brightnessEntity, brightnessEntity)
            )
          );
        }
        if (!pathname.endsWith("/state/history")) {
          return Promise.resolve(Response.json({ items: [] }));
        }
        pages.push([
          searchParams.get("disposition"),
          searchParams.get("cursor"),
        ]);
        if (pages.length === 4) {
          return Promise.resolve(new Response(null, { status: 503 }));
        }
        return Promise.resolve(
          Response.json({
            items: [
              {
                observation_id: `history_${pages.length}`,
                disposition: "applied",
                observed_at: brightnessEntity.state.observed_at,
                adapter_received_at: brightnessEntity.state.observed_at,
                value: 51,
              },
            ],
            next_cursor: "older+page",
          })
        );
      })
    );
    renderEntity("ent_brightness");
    await screen.findByText("history_1");
    fireEvent.click(screen.getByRole("button", { name: "Next page" }));
    await screen.findByText("history_2");
    fireEvent.click(screen.getByRole("button", { name: "All" }));
    await screen.findByText("history_3");
    const latest = screen.getByRole("button", {
      name: "Latest / Refresh history",
    });
    fireEvent.click(latest);
    await screen.findByText(/History not refreshed/u);
    expect(screen.getByText("history_3")).toBeTruthy();
    fireEvent.click(latest);
    await screen.findByText("history_5");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(pages).toStrictEqual([
      ["state-updates", null],
      ["state-updates", "older+page"],
      ["all", null],
      ["all", null],
      ["all", null],
    ]);
  });

  it("checks enablement with one GET after reconnect without replaying the PATCH", async () => {
    const requests = mountBrightness();
    await screen.findByRole("cell", { name: "51%" });
    const patch = Promise.withResolvers<Response>();
    requests.mockReturnValueOnce(patch.promise);
    fireEvent.click(screen.getByRole("switch", { name: "Enabled" }));
    onlineManager.setOnline(false);
    patch.reject(new TypeError("Disconnected"));
    await screen.findByText(/could not confirm/u);
    const beforeReconnect = requests.mock.calls.length;
    await act(async () => {
      onlineManager.setOnline(true);
      await Promise.resolve();
    });
    expect(requests).toHaveBeenCalledTimes(beforeReconnect);
    const changed = { ...brightnessEntity, enabled: false };
    requests.mockResolvedValueOnce(
      Response.json(pairedEntityResponse(changed, changed))
    );
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() =>
      expect(
        screen
          .getByRole("switch", { name: "Enabled" })
          .getAttribute("aria-checked")
      ).toBe("false")
    );
    const writes = requests.mock.calls.filter(
      (call) => !isReadOnlyRequest(call)
    );
    expect(writes.map(([, init]) => init?.method)).toStrictEqual(["PATCH"]);
    expect(requests).toHaveBeenCalledTimes(beforeReconnect + 1);
    expect(
      requests.mock.calls
        .slice(beforeReconnect)
        .filter(isReadOnlyRequest)
        .map(([url]) => url)
    ).toStrictEqual(["/v1/entities/ent_brightness"]);
  });

  it.each([
    { status: "dispatched", message: /accepted with no observation/u },
    { status: "satisfied", message: /obs=obs_new value=50/u },
    { status: "disconnect", message: /could not confirm.*Refresh history/u },
  ])(
    "checks Command history without replay after $status",
    async ({ status, message }) => {
      let posts = 0;
      let historyReads = 0;
      let detailReads = 0;
      const record = {
        id: "cmd_new",
        operation: "set",
        parameters: { value: 50 },
        status: status === "disconnect" ? "dispatched" : status,
        requested_at: brightnessEntity.state.observed_at,
      };
      vi.stubGlobal(
        "fetch",
        vi.fn<typeof fetch>((input, init) => {
          const path = new URL(String(input), "http://localhost").pathname;
          if (init?.method === "POST") {
            posts += 1;
            if (status === "disconnect") {
              return Promise.reject(new TypeError("Disconnected"));
            }
            const receipt = { command_id: record.id, status };
            return Promise.resolve(
              Response.json(
                status === "satisfied"
                  ? { ...receipt, observation_id: "obs_new", value: 50 }
                  : receipt
              )
            );
          }
          if (path.endsWith("/commands")) {
            historyReads += 1;
            return Promise.resolve(
              Response.json({ items: posts ? [record] : [] })
            );
          }
          if (path === "/v1/entities/ent_brightness") {
            detailReads += 1;
            return Promise.resolve(
              Response.json(
                pairedEntityResponse(brightnessEntity, brightnessEntity)
              )
            );
          }
          return Promise.resolve(Response.json({ items: [] }));
        })
      );
      renderEntity("ent_brightness");
      await screen.findByText("No commands sent yet.");
      fireEvent.click(screen.getByRole("button", { name: "Send command" }));
      await screen.findByText(message);
      if (status === "disconnect") {
        fireEvent.click(
          screen.getByRole("button", { name: "Refresh history" })
        );
      }
      await screen.findByText("cmd_new");
      expect(detailReads).toBe(status === "disconnect" ? 1 : 2);
      expect(historyReads).toBe(2);
      expect(posts).toBe(1);
    }
  );

  it.each([
    { reason: "empty", body: null },
    { reason: "missing status", body: {} },
    { reason: "missing Command ID", body: { status: "dispatched" } },
    {
      reason: "missing evidence",
      body: { command_id: "cmd_new", status: "satisfied" },
    },
  ])("reports an unconfirmed Command: $reason", async ({ body }) => {
    const requests = mountBrightness();
    await screen.findByText("No commands sent yet.");
    requests.mockResolvedValueOnce(
      body === null ? new Response(null) : Response.json(body)
    );
    const before = requests.mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "Send command" }));
    await screen.findByText(/could not confirm.*Refresh history/u);
    expect(screen.queryByText("Command result JSON")).toBeNull();
    expect(
      requests.mock.calls.slice(before).map(([, init]) => init?.method)
    ).toStrictEqual(["POST"]);
  });

  it("offers canonical brightness percentages without support maximum or step", async () => {
    const fetchMock = mountBrightness();
    await screen.findByRole("heading", { name: "Lamp brightness" });
    await screen.findByRole("cell", { name: "51%" });
    expect(screen.getByText("0%", { selector: "svg text" })).toBeTruthy();
    expect(screen.getByText("100%", { selector: "svg text" })).toBeTruthy();
    const parameters =
      screen.getByLabelText<HTMLTextAreaElement>("parameters (JSON)");
    await waitFor(() => expect(parameters.value).toBe('{"value":50}'));
    for (const value of [0, 50, 100]) {
      fireEvent.click(
        screen.getByRole("button", { name: `brightness ${value}%` })
      );
      expect(parameters.value).toBe(`{"value":${value}}`);
    }
    // Selecting a preset only edits the form; it never dispatches a Command.
    expect(fetchMock.mock.calls.every(isReadOnlyRequest)).toBeTruthy();
  });

  it("shows paired raw entity JSON without redundant fields", async () => {
    mountBrightness();
    await screen.findByRole("heading", { name: "Lamp brightness" });
    fireEvent.click(screen.getByRole("button", { name: "Raw entity JSON" }));
    const rawText = document.querySelector("pre")?.textContent;
    if (!rawText) {
      throw new Error("raw entity JSON is missing");
    }
    const raw = JSON.parse(rawText);
    expect(raw.state).toMatchObject({
      canonical: { value: 51, unit: "%" },
      display: { value: 51, unit: "%" },
    });
    expect(raw.state).not.toHaveProperty("value");
    expect(raw).not.toHaveProperty("quantities");
  });

  it("shows lock commands when set is supported", async () => {
    const fetchMock = mountLock({ set: {} });
    await screen.findByRole("heading", { name: "Door lock" });
    const parameters =
      screen.getByLabelText<HTMLTextAreaElement>("parameters (JSON)");
    await waitFor(() => expect(parameters.value).toBe('{"value":"locked"}'));
    fireEvent.click(screen.getByRole("button", { name: "unlock" }));
    expect(parameters.value).toBe('{"value":"unlocked"}');
    fireEvent.click(screen.getByRole("button", { name: "lock" }));
    expect(parameters.value).toBe('{"value":"locked"}');
    expect(fetchMock.mock.calls.every(isReadOnlyRequest)).toBeTruthy();
  });

  it("omits lock controls when set is unsupported", async () => {
    const fetchMock = mountLock({});
    await screen.findByRole("heading", { name: "Door lock" });
    expect(screen.queryByLabelText("parameters (JSON)")).toBeNull();
    expect(screen.queryByRole("button", { name: "lock" })).toBeNull();
    expect(screen.queryByRole("button", { name: "unlock" })).toBeNull();
    expect(fetchMock.mock.calls.every(isReadOnlyRequest)).toBeTruthy();
  });

  it("summarizes a forecast snapshot instead of printing its State inline", async () => {
    const value = {
      periods: [
        {
          starts_at: "2026-11-09T06:00:00Z",
          date: "2026-11-09",
          condition: "rain",
          temperature_min: 1,
          temperature_max: 9,
        },
        {
          starts_at: "2026-11-10T06:00:00Z",
          date: "2026-11-10",
          condition: "clear-day",
          temperature_min: -2,
          temperature_max: 5,
        },
      ],
    };
    const entity = {
      id: "ent_daily",
      type: "hearth.dailyforecast/v1",
      name: "Daily forecast",
      device_id: "dev_weather",
      adapter_id: "pirateweather",
      enabled: true,
      support: { state: {}, operations: {} },
      availability: {
        status: "available",
        source: "adapter",
        since: "2026-11-09T12:00:00Z",
      },
      quantities: Object.fromEntries(
        value.periods.flatMap((_, index) =>
          ["temperature_min", "temperature_max"].map((field) => [
            `/periods/${index}/${field}`,
            { unit: "Cel", label: "°C", fraction_digits: 1 },
          ])
        )
      ),
      state: {
        value,
        observation_id: "obs_daily",
        observed_at: "2026-11-09T12:00:00Z",
      },
    };
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input) => {
        const path = new URL(String(input), "http://localhost").pathname;
        if (path.endsWith("/state/history")) {
          return Promise.resolve(
            Response.json({
              items: [
                {
                  observation_id: "obs_daily",
                  value,
                  disposition: "applied",
                  observed_at: "2026-11-09T12:00:00Z",
                  adapter_received_at: "2026-11-09T12:00:00Z",
                },
              ],
            })
          );
        }
        const canonical = {
          ...entity,
          quantities: Object.fromEntries(
            Object.keys(entity.quantities).map((field) => [
              field,
              { unit: "Cel", label: "Cel", fraction_digits: 1 },
            ])
          ),
        };
        return Promise.resolve(
          Response.json(
            path === "/v1/entities/ent_daily"
              ? pairedEntityResponse(entity, canonical)
              : { items: [], next_cursor: null }
          )
        );
      })
    );
    renderEntity("ent_daily");
    await screen.findByRole("heading", { name: "Daily forecast" });
    await screen.findByRole("cell", {
      name: "2 daily periods from Mon, Nov 9",
    });
    expect(
      screen.getByText(/^2 daily periods from Mon, Nov 9 obs=obs_daily/u)
    ).toBeTruthy();
    expect(
      screen.getByText("Forecast snapshots are listed below; no chart.")
    ).toBeTruthy();
    expect(screen.queryByText(/"periods"/u)).toBeNull();
  });

  it("summarizes a daily outlook in its facts and history", async () => {
    const outlook = fixtureEntity(801);
    const state = outlook.state as NonNullable<typeof outlook.state>;
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input) => {
        const path = new URL(String(input), "http://localhost").pathname;
        if (path.endsWith("/state/history")) {
          return Promise.resolve(
            Response.json({
              items: [
                {
                  observation_id: state.observation_id,
                  value: state.value,
                  disposition: "applied",
                  observed_at: state.observed_at,
                  adapter_received_at: state.adapter_received_at,
                },
              ],
            })
          );
        }
        return Promise.resolve(
          Response.json(
            path === `/v1/entities/${outlook.id}`
              ? pairedEntityResponse(outlook, outlook)
              : { items: [], next_cursor: null }
          )
        );
      })
    );
    renderEntity(outlook.id);
    await screen.findByRole("heading", { name: "Allergy outlook" });
    await screen.findByRole("cell", {
      name: "5 days · worst: Ragweed Pollen Extreme, Wed",
    });
    expect(screen.getByText(/^5 days · worst: .+ obs=/u)).toBeTruthy();
    expect(
      screen.getByText("Forecast snapshots are listed below; no chart.")
    ).toBeTruthy();
    expect(screen.queryByText(/"periods"/u)).toBeNull();
  });

  it("offers RGB presets and an example without sending a command", async () => {
    const entity = {
      id: "ent_rgb",
      type: "hearth.colorrgb/v1",
      name: "Lamp color",
      device_id: "dev_lamp",
      adapter_id: "esphome",
      enabled: true,
      support: { state: {}, operations: { set: {} } },
      quantities: Object.fromEntries(
        ["red", "green", "blue"].map((field) => [
          `/${field}`,
          { unit: "1", label: "", fraction_digits: 0 },
        ])
      ),
      availability: {
        status: "available",
        source: "adapter",
        since: "2026-11-04T12:00:00Z",
      },
      state: {
        value: { active: true, red: 12, green: 128, blue: 255 },
        observation_id: "obs_rgb",
        observed_at: "2026-11-04T12:00:00Z",
      },
    };
    const fetchMock = vi.fn<typeof fetch>((input) => {
      const path = new URL(String(input), "http://localhost").pathname;
      return Promise.resolve(
        Response.json(
          path === "/v1/entities/ent_rgb"
            ? pairedEntityResponse(entity, entity)
            : { items: [], next_cursor: null }
        )
      );
    });
    vi.stubGlobal("fetch", fetchMock);
    renderEntity("ent_rgb");
    await screen.findByText("RGB 12, 128, 255, active");
    const parameters =
      screen.getByLabelText<HTMLTextAreaElement>("parameters (JSON)");
    await waitFor(() =>
      expect(parameters.value).toBe('{"red":255,"green":0,"blue":0}')
    );
    for (const [label, value] of [
      ["red", '{"red":255,"green":0,"blue":0}'],
      ["green", '{"red":0,"green":255,"blue":0}'],
      ["blue", '{"red":0,"green":0,"blue":255}'],
      ["white", '{"red":255,"green":255,"blue":255}'],
    ]) {
      fireEvent.click(screen.getByRole("button", { name: label }));
      expect(parameters.value).toBe(value);
    }
    expect(fetchMock.mock.calls.every(isReadOnlyRequest)).toBeTruthy();
  });

  it.each(["Good", ""])(
    "shows read-only text State %j without JSON quotes",
    async (value) => {
      const entity = {
        id: "ent_voc",
        type: "hearth.textsensor/v1",
        name: "VOC Quality",
        device_id: "dev_sensor",
        adapter_id: "esphome",
        enabled: true,
        support: { state: {}, operations: {} },
        availability: {
          status: "available",
          source: "adapter",
          since: "2026-11-04T12:00:00Z",
        },
        state: {
          value,
          observation_id: "obs_voc",
          observed_at: "2026-11-04T12:00:00Z",
        },
      };
      vi.stubGlobal(
        "fetch",
        vi.fn<typeof fetch>((input) => {
          const path = new URL(String(input), "http://localhost").pathname;
          return Promise.resolve(
            Response.json(
              path === "/v1/entities/ent_voc"
                ? pairedEntityResponse(entity, entity)
                : { items: [], next_cursor: null }
            )
          );
        })
      );
      renderEntity("ent_voc");
      await screen.findByRole("heading", { name: "VOC Quality" });
      const stateValue = screen.getByText("State", {
        selector: "dt",
      }).nextElementSibling;
      if (!stateValue) {
        throw new Error("State definition is missing");
      }
      expect(stateValue.textContent).toBe(
        `${value} obs=obs_voc at 2026-11-04T12:00:00Z`
      );
      expect(screen.getByText("Read-only entity")).toBeTruthy();
      expect(screen.queryByLabelText("parameters (JSON)")).toBeNull();
    }
  );
});
