import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { StrictMode } from "react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  deviceId,
  entityId,
  fixtureEntity,
  fixtureNow,
} from "../../../../../.storybook/fixtures";
import { pairedEntityResponse } from "../../../../../.storybook/paired-fixtures";
import type { FieldEntity } from "../../bindings/entity";
import { ViewDataProvider } from "../../data/provider";
import { resetDeviceNames } from "../device-name";
import { BoundAirPurifier } from "./air-purifier";
import type { AirPurifierProps } from "./schema";

const device = deviceId(1);
type Entity = FieldEntity & { device_id: string };
const binding = (n: number, type: string) => ({
  kind: "entity-state" as const,
  entity_id: entityId(n),
  entity_type: type,
});
const powerBinding = (n: number) => ({
  ...binding(n, "hearth.power/v1"),
  entity_type: "hearth.power/v1" as const,
});
const choiceBinding = (n: number) => ({
  ...binding(n, "hearth.enumsetting/v1"),
  entity_type: "hearth.enumsetting/v1" as const,
});
const numericBinding = (n: number) => ({
  ...binding(n, "hearth.numericsensor/v1"),
  entity_type: "hearth.numericsensor/v1" as const,
});
const props: AirPurifierProps = {
  layout: "card",
  label: "Purifier",
  power: powerBinding(301),
  pm25: numericBinding(302),
  filter_life: numericBinding(303),
  mode: choiceBinding(304),
  fan_level: choiceBinding(305),
  display: powerBinding(306),
  child_lock: powerBinding(307),
};
const fixture = (): Entity[] =>
  [301, 302, 303, 304, 305, 306, 307].map((number) => {
    const value = fixtureEntity(number);
    const quantity = value.quantities?.[""];
    if (quantity) {
      quantity.fraction_digits = 0;
    }
    return value;
  });

const autoDisabledFixture = () => {
  const values = fixture();
  if (!values[3].state) {
    throw new Error("fixture mode has no State");
  }
  values[3].state.value = "auto";
  values[3].enabled = false;
  values[4].enabled = false;
  values[5].enabled = false;
  values[1].availability.status = "unavailable";
  return values;
};
interface Post {
  id: string;
  body: { operation: string; parameters: { value: unknown } };
  respond: (response: Response) => void;
}
const setValue = (number: number, value: boolean | string) => ({
  id: entityId(number),
  body: { operation: "set", parameters: { value } },
  respond: expect.any(Function),
});

const response = (body: unknown, status = 200) =>
  Response.json(body, { status });
const core = (values: Entity[]) => {
  const entities = new Map(values.map((value) => [value.id, value]));
  const commands = new Map<string, string>();
  for (const value of values) {
    const { operations } = value.support as { operations: object };
    if (value.enabled && Object.hasOwn(operations, "set")) {
      commands.set(`POST /v1/entities/${value.id}/commands`, value.id);
    }
  }
  const posts: Post[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const request = `${init?.method ?? "GET"} ${input}`;
    if (request === `GET /v1/devices/${device}?entity_limit=1`) {
      return Promise.resolve(response({ id: device, name: "Purifier unit" }));
    }
    for (const value of entities.values()) {
      const path = `/v1/entities/${value.id}`;
      if (request === `GET ${path}`) {
        return Promise.resolve(response(pairedEntityResponse(value, value)));
      }
    }
    const id = commands.get(request);
    if (!id) {
      expect.soft([...commands.keys()]).toContain(request);
      throw new Error(`Unexpected request: ${request}`);
    }
    const answer = Promise.withResolvers<Response>();
    posts.push({
      id,
      body: JSON.parse(String(init?.body)),
      respond: answer.resolve,
    });
    return answer.promise;
  });
  return {
    entities,
    posts,
    satisfy(post: Post) {
      const value = entities.get(post.id);
      if (!value) {
        throw new Error(`Unknown Entity ${post.id}`);
      }
      value.state = {
        value: post.body.parameters.value,
        observed_at: "2026-11-09T10:00:01Z",
      };
      post.respond(
        response({
          command_id: "cmd",
          status: "satisfied",
          observation_id: "obs",
          value: post.body.parameters.value,
        })
      );
    },
    fail(post: Post) {
      post.respond(response({ status: 502, detail: "Rejected" }, 502));
    },
  };
};
const flush = () => act(() => vi.advanceTimersByTimeAsync(0));
const mount = async (children: ReactNode) => {
  render(
    <StrictMode>
      <ViewDataProvider>{children}</ViewDataProvider>
    </StrictMode>,
    { wrapper: MemoryRouter }
  );
  await flush();
};

describe("air purifier view", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(fixtureNow));
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("renders readings, filter warning and observed mode", async () => {
    core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.getByText("On")).toBeTruthy();
    expect(screen.getByText("Manual · fan 2")).toBeTruthy();
    expect(screen.getByText("Good")).toBeTruthy();
    expect(screen.getByText("Replace the filter soon")).toBeTruthy();
  });

  it("offers writable controls and switches", async () => {
    core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.getByRole("radiogroup", { name: "Mode" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Raise fan level" })
    ).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Display" })).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Child lock" })).toBeTruthy();
  });

  it("reveals independent Source links", async () => {
    resetDeviceNames();
    core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    await flush();
    const deviceLinks = screen.getAllByRole("link", { name: "Purifier unit" });
    expect(deviceLinks).toHaveLength(7);
    expect(deviceLinks[0].getAttribute("href")).toBe(`/devices/${device}`);
    expect(screen.getAllByRole("link")).toHaveLength(14);
  });

  it("omits unbound roles and does not offer controls without set support", async () => {
    const values = fixture();
    values[0].support = { state: {}, operations: {} };
    core(values);
    await mount(
      <BoundAirPurifier layout="card" power={props.power} pm25={props.pm25} />
    );
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.queryByText("Filter life")).toBeNull();
    expect(screen.queryByRole("radiogroup", { name: "Mode" })).toBeNull();
  });

  it("keeps bound read-only roles in Source without rendering their controls", async () => {
    const values = fixture();
    for (const value of values) {
      const support = value.support as { operations: object };
      support.operations = {};
    }
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.queryByRole("radiogroup", { name: "Mode" })).toBeNull();
    expect(screen.queryByRole("group", { name: "Fan level" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(screen.getAllByRole("link")).toHaveLength(14);
  });

  it("lets an agent send a mode Command by name", async () => {
    const agent = createAgent();
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    const mode = agent.snapshot().find((entry) => entry.label === "Mode");
    expect(mode).toMatchObject({
      component: "segmented-control",
      actions: ["setValue"],
    });
    const sleep = mode?.items?.find((item) => item.label === "Sleep");
    expect(sleep).toBeDefined();
    vi.useRealTimers();
    const result = await agent.act({
      steps: [{ ref: "Mode", action: "setValue", args: [sleep?.label] }],
    });
    expect(result.ok).toBeTruthy();
    expect(api.posts).toStrictEqual([setValue(304, "sleep")]);
  });

  it("sends a mode string and shows the requested mode without changing the observed reading", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    fireEvent.click(screen.getByRole("radio", { name: "Sleep" }));
    await flush();
    expect(api.posts).toStrictEqual([setValue(304, "sleep")]);
    expect(
      screen.getByRole("radio", { name: "Sleep" }).getAttribute("aria-checked")
    ).toBe("true");
    expect(screen.getByText("Switching to Sleep…")).toBeTruthy();
    expect(screen.getByText("Manual · fan 2")).toBeTruthy();
  });

  it("sends a fan string while a mode change is pending", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    fireEvent.click(screen.getByRole("radio", { name: "Sleep" }));
    await flush();
    fireEvent.click(screen.getByRole("button", { name: "Raise fan level" }));
    await flush();
    expect(api.posts).toStrictEqual([
      setValue(304, "sleep"),
      setValue(305, "3"),
    ]);
    expect(screen.getByText("Setting fan level to 3…")).toBeTruthy();
    expect(screen.getByText("Manual · fan 2")).toBeTruthy();
    api.satisfy(api.posts[1]);
    await flush();
    await flush();
    expect(screen.getByText("Switching to Sleep…")).toBeTruthy();
    api.satisfy(api.posts[0]);
    await flush();
    await flush();
    expect(
      document.querySelector('[data-slot="purifier-detail"]')?.textContent
    ).toBe("Sleep");
  });

  it("leaves every mode unselected when no mode has been observed", async () => {
    const values = fixture();
    Reflect.deleteProperty(values[3], "state");
    const api = core(values);
    await mount(<BoundAirPurifier {...props} />);
    const mode = screen.getByRole("radiogroup", { name: "Mode" });
    expect(
      within(mode)
        .getAllByRole("radio")
        .map((radio) => radio.getAttribute("aria-checked"))
    ).toStrictEqual(["false", "false", "false"]);
    expect(api.posts).toHaveLength(0);
    fireEvent.click(within(mode).getByRole("radio", { name: "Sleep" }));
    await flush();
    expect(api.posts).toStrictEqual([setValue(304, "sleep")]);
  });

  it("keeps the most recent failure until that control is requested again", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    expect(
      screen.getByRole("article").querySelector('[data-slot="control-status"]')
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Raise fan level" }));
    await flush();
    expect(api.posts).toStrictEqual([setValue(305, "3")]);
    api.fail(api.posts[0]);
    await flush();
    expect(
      within(screen.getByRole("alert")).getByText(
        "Fan level: Change rejected. Try again."
      )
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Raise fan level" }));
    await flush();
    expect({
      posts: api.posts,
      alert: screen.queryByRole("alert"),
    }).toStrictEqual({
      posts: [setValue(305, "3"), setValue(305, "3")],
      alert: null,
    });
    expect(screen.getByText("Setting fan level to 3…")).toBeTruthy();
  });

  it("names a power request in the shared status", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    fireEvent.click(screen.getByRole("switch", { name: "Purifier power" }));
    await flush();
    expect(api.posts).toStrictEqual([setValue(301, false)]);
    expect(screen.getByText("Turning off…")).toBeTruthy();
  });

  it("names display and child-lock requests in the shared status", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} />);
    fireEvent.click(screen.getByRole("switch", { name: "Purifier power" }));
    await flush();
    fireEvent.click(screen.getByRole("switch", { name: "Display" }));
    await flush();
    expect(api.posts).toStrictEqual([
      setValue(301, false),
      setValue(306, false),
    ]);
    expect(screen.getByText("Turning the display off…")).toBeTruthy();
    fireEvent.click(screen.getByRole("switch", { name: "Child lock" }));
    await flush();
    expect(api.posts).toStrictEqual([
      setValue(301, false),
      setValue(306, false),
      setValue(307, true),
    ]);
    expect(screen.getByText("Locking the controls…")).toBeTruthy();
  });

  it("marks the stored manual level hollow in auto", async () => {
    const values = autoDisabledFixture();
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.getByText("Level 2 kept for Manual")).toBeTruthy();
    expect(
      document.querySelector<HTMLElement>('[data-slot="fan-pips"]')?.dataset
        .stored
    ).toBeDefined();
  });

  it("disables controls for disabled and unavailable Entities", async () => {
    const values = autoDisabledFixture();
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(
      (screen.getByRole("switch", { name: "Display" }) as HTMLButtonElement)
        .disabled
    ).toBeTruthy();
    expect(
      (screen.getByRole("radio", { name: "Sleep" }) as HTMLButtonElement)
        .disabled
    ).toBeTruthy();
    expect(
      (
        screen.getByRole("button", {
          name: "Raise fan level",
        }) as HTMLButtonElement
      ).disabled
    ).toBeTruthy();
    const row = screen.getByText("PM2.5").closest("li");
    if (!row) {
      throw new Error("PM2.5 row is missing");
    }
    expect(within(row).getByText("Unavailable")).toBeTruthy();
  });

  it("treats a fan as active when the mode has no manual choice", async () => {
    const values = fixture();
    if (!values[3].state) {
      throw new Error("fixture mode has no State");
    }
    values[3].state.value = "auto";
    values[3].support = {
      state: { choices: ["auto", "sleep"] },
      operations: { set: {} },
    };
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.getByText("Level 2 of 4")).toBeTruthy();
    expect(
      document.querySelector<HTMLElement>('[data-slot="fan-pips"]')?.dataset
        .stored
    ).toBeUndefined();
  });

  it("shows all-unavailable at card level", async () => {
    const values = fixture();
    for (const value of values) {
      value.availability.status = "unavailable";
    }
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(
      screen.getByRole("article").querySelector("header")?.textContent
    ).toContain("Unavailable");
  });

  it("names no air category when the PM2.5 sensor declares no scale", async () => {
    const values = fixture();
    const [, pm] = values;
    if (pm.quantities?.[""]) {
      delete pm.quantities[""].scale;
    }
    core(values);
    await mount(<BoundAirPurifier {...props} layout="tile" />);
    const card = screen.getByRole("article");
    expect(card.textContent).toContain("PM2.5 7 µg/m³");
    expect(within(card).queryByText("Good")).toBeNull();
  });

  it("renders the quick tile", async () => {
    core(fixture());
    await mount(<BoundAirPurifier {...props} layout="tile" />);
    const card = screen.getByRole("article");
    expect(within(card).getByText("Manual")).toBeTruthy();
    expect(within(card).getByText("Good")).toBeTruthy();
    expect(card.textContent).toContain("PM2.5 7 µg/m³");
  });

  it("sends a single power change from the quick tile", async () => {
    const api = core(fixture());
    await mount(<BoundAirPurifier {...props} layout="tile" />);
    const card = screen.getByRole("article");
    fireEvent.click(within(card).getByRole("switch"));
    await flush();
    expect(api.posts).toStrictEqual([setValue(301, false)]);
    expect(within(card).getByText("Turning off…")).toBeTruthy();
  });

  it("does not make a read-only tile a press target", async () => {
    const values = fixture();
    values[0].support = { state: {}, operations: {} };
    const api = core(values);
    await mount(<BoundAirPurifier {...props} layout="tile" />);
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.getByText("Read-only")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(api.posts).toHaveLength(0);
  });

  it("states the oldest reading it shows, not a hidden read-only setting", async () => {
    const values = fixture();
    const oldestVisible = "2026-11-09T09:55:30Z";
    values[2].state = { value: 6, observed_at: oldestVisible };
    values[6].support = { state: {}, operations: {} };
    values[6].state = { value: false, observed_at: "2026-11-01T10:00:00Z" };
    core(values);
    await mount(<BoundAirPurifier {...props} />);
    expect(screen.getByText("Oldest 5m ago").getAttribute("datetime")).toBe(
      oldestVisible
    );
  });
});
