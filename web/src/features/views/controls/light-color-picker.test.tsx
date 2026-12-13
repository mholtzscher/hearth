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
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { KEYBOARD_SETTLE_MS } from "../../../components/device-slider";
import { stubSheetLayout } from "../../../components/sheet-test-layout";
import type { FieldEntity } from "../bindings/entity";
import { BoundDevice } from "../cards/device/device";
import { ViewDataProvider } from "../data/provider";

const at = "2026-11-13T10:00:00Z";
const settable = { state: {}, operations: { set: {} } };
const quantitiesFor = (type: string): FieldEntity["quantities"] => {
  switch (type) {
    case "brightness": {
      return { "": { unit: "%", label: "%", fraction_digits: 0 } };
    }
    case "colortemp": {
      return {
        "/value": { unit: "mired", label: "mired", fraction_digits: 0 },
      };
    }
    case "colorhs": {
      return {
        "/hue": { unit: "deg", label: "°", fraction_digits: 0 },
        "/saturation": { unit: "%", label: "%", fraction_digits: 0 },
      };
    }
    case "colorrgb": {
      return Object.fromEntries(
        ["red", "green", "blue"].map((channel) => [
          `/${channel}`,
          { unit: "1", label: "", fraction_digits: 0 },
        ])
      );
    }
    default: {
      return {};
    }
  }
};
const entity = (type: string, value: unknown): FieldEntity => ({
  id: `ent_${type}`,
  type: `hearth.${type}/v1`,
  name: type,
  enabled: true,
  availability: { status: "available" },
  support: settable,
  quantities: quantitiesFor(type),
  state:
    value === undefined
      ? null
      : { value, observed_at: at, observation_id: `obs_${type}` },
});
const temperature = () => ({
  ...entity("colortemp", { active: true, value: 370 }),
  support: {
    state: { minimum: 153, maximum: 499 },
    operations: { set: { step: 5 } },
  },
});
interface Post {
  entityId: string;
  body: { operation: string; parameters: Record<string, unknown> };
  respond: (response: Response) => void;
}

/** Read a required descendant, failing loudly when the markup changes shape. */
const requireElement = (root: ParentNode, selector: string) => {
  const element = root.querySelector<HTMLElement>(selector);
  if (!element) {
    throw new Error(`Missing ${selector}`);
  }
  return element;
};
const submit = (scope: HTMLElement, name: string) => {
  const form = within(scope).getByRole("button", { name }).closest("form");
  if (!form) {
    throw new Error(`The ${name} button is not inside a form`);
  }
  fireEvent.submit(form);
};

/** Real view parsing/cache/queue, with HTTP held at the documented Core boundary. */
const mount = async (
  colors: FieldEntity[],
  cards = 1,
  brightnessSettable = true,
  powerSettable = true
) => {
  const posts: Post[] = [];
  const entities = [entity("power", true), entity("brightness", 64), ...colors];
  if (!brightnessSettable) {
    entities[1].support = { state: {}, operations: {} };
  }
  if (!powerSettable) {
    entities[0].support = { state: {}, operations: {} };
  }
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    if (init?.method === "POST") {
      // The Command stays pending until the test settles it.
      const response = Promise.withResolvers<Response>();
      posts.push({
        entityId: String(input).split("/")[3],
        body: JSON.parse(String(init.body)),
        respond: response.resolve,
      });
      return response.promise;
    }
    return Promise.resolve(
      Response.json({
        id: "dev_lamp",
        name: "Lamp",
        entities,
        next_entity_cursor: null,
      })
    );
  });
  render(
    <StrictMode>
      <ViewDataProvider>
        {Array.from({ length: cards }, (_, i) => (
          <BoundDevice
            key={i}
            device={{ kind: "device", device_id: "dev_lamp" }}
          />
        ))}
      </ViewDataProvider>
    </StrictMode>,
    { wrapper: MemoryRouter }
  );
  await act(() => vi.advanceTimersByTimeAsync(0));
  const settle = async (index = 0, status = 200) => {
    const post = posts[index];
    if (status === 200) {
      for (const source of colors) {
        if (source.id === post.entityId) {
          source.state = {
            value: { active: true, ...post.body.parameters },
            observed_at: "2026-11-13T10:00:01Z",
            observation_id: `obs_${index}`,
          };
        } else if (
          source.type !== "hearth.colormode/v1" &&
          source.state &&
          typeof source.state.value === "object"
        ) {
          source.state.value = { ...source.state.value, active: false };
        }
      }
      post.respond(
        Response.json({
          command_id: `cmd_${index}`,
          status: "satisfied",
          observation_id: `obs_${index}`,
          value: post.body.parameters,
        })
      );
    } else {
      post.respond(Response.json({ title: "Problem", status }, { status }));
    }
    await act(() => vi.advanceTimersByTimeAsync(0));
    await act(() => vi.advanceTimersByTimeAsync(0));
  };
  return { posts, entities, settle };
};
const open = () => {
  fireEvent.click(screen.getByRole("button", { name: /Lamp: Adjust/u }));
  return screen.getByRole("dialog", { name: "Light color" });
};
const observeColor = async (source: FieldEntity, value: object) => {
  source.state = {
    value: { active: true, ...value },
    observed_at: new Date().toISOString(),
    observation_id: `obs_${Date.now()}`,
  };
  await act(() => vi.advanceTimersByTimeAsync(10_000));
};
const phoneLayout = () => {
  stubSheetLayout();
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
    addEventListener() {},
    removeEventListener() {},
  }));
};
const openSheet = async () => {
  fireEvent.click(screen.getByRole("button", { name: /Lamp: Adjust/u }));
  await act(() => vi.advanceTimersByTimeAsync(0));
  return screen.getByRole("dialog", { name: "Light color" });
};
const keySteps = (slider: HTMLElement, ...keys: string[]) => {
  for (const key of keys) {
    fireEvent.keyDown(slider, { key });
    fireEvent.keyUp(slider, { key });
  }
};
const setBrightnessTo40 = () => {
  const slider = screen.getByRole("slider", { name: "Lamp brightness" });
  keySteps(
    slider,
    "PageDown",
    "PageDown",
    "ArrowLeft",
    "ArrowLeft",
    "ArrowLeft",
    "ArrowLeft"
  );
};
const pendingColorStatuses = () =>
  screen
    .getAllByRole("status")
    .filter((status) => status.textContent?.startsWith("Setting color"));

describe("Light color picker", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-13T10:00:30Z"));
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("only offers supported controls, and sends nothing on render, refresh, opening, or mode selection", async () => {
    const core = await mount([
      temperature(),
      entity("colorhs", { active: false, hue: 205, saturation: 80 }),
    ]);
    const picker = open();
    fireEvent.click(within(picker).getByRole("radio", { name: "Color" }));
    await act(() => vi.advanceTimersByTimeAsync(20_000));
    expect(core.posts).toHaveLength(0);
    expect(within(picker).getAllByRole("slider")).toHaveLength(2);
    const controls = createAgent()
      .snapshot()
      .filter((entry) => entry.component === "slider");
    expect(controls.map((entry) => entry.label)).toStrictEqual(
      expect.arrayContaining(["Hue", "Saturation"])
    );
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("reports absolute-step bounds for the temperature slider", async () => {
    await mount([temperature()]);
    const picker = open();
    const slider = within(picker).getByRole("slider", {
      name: "Color temperature",
    });
    expect(slider.getAttribute("min")).toBe("-495");
    expect(slider.getAttribute("max")).toBe("-155");
    expect(slider.getAttribute("step")).toBe("5");
  });

  it("sends one temperature Command on release, preserving the observed reading", async () => {
    const core = await mount([temperature()]);
    const picker = open();
    const slider = within(picker).getByRole("slider", {
      name: "Color temperature",
    });
    const track = slider.closest('[data-slot="slider-track"]');
    if (!track) {
      throw new Error("Missing temperature track");
    }
    vi.spyOn(track, "getBoundingClientRect").mockReturnValue(
      new DOMRect(0, 0, 340, 4)
    );
    const pointer = {
      pointerId: 1,
      pointerType: "mouse",
      isPrimary: true,
      button: 0,
      buttons: 1,
      clientY: 2,
    };
    fireEvent.pointerDown(track, { ...pointer, clientX: 195 });
    fireEvent.pointerMove(track, { ...pointer, clientX: 245 });
    await act(() => vi.advanceTimersToNextFrame());
    const exact = within(picker).getByRole<HTMLInputElement>("textbox", {
      name: /Exact value/u,
    });
    expect({ preview: exact.value, posts: core.posts }).toStrictEqual({
      preview: "250",
      posts: [],
    });
    fireEvent.pointerUp(track, { ...pointer, clientX: 245 });
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(core.posts.map((post) => [post.entityId, post.body])).toStrictEqual([
      ["ent_colortemp", { operation: "set", parameters: { value: 250 } }],
    ]);
    expect(
      within(screen.getByRole("article")).getByText(
        "Color temperature 370 mired"
      )
    ).toBeTruthy();
    expect(
      within(picker).getByText("Setting white to 250 mired…")
    ).toBeTruthy();
    await core.settle();
    expect(
      within(screen.getByRole("article")).getByText(
        "Color temperature 250 mired"
      )
    ).toBeTruthy();
  });

  it("keeps invalid temperature drafts and only sends an exact device step", async () => {
    const core = await mount([temperature()]);
    const picker = open();
    const input = within(picker).getByRole("textbox", { name: /Exact value/u });
    for (const value of ["150", "153", "157", "500", "250.", "2e2", ""]) {
      fireEvent.change(input, { target: { value } });
      fireEvent.blur(input);
      expect(input).toHaveProperty("value", value);
      expect(input.getAttribute("aria-invalid")).toBe("true");
      submit(picker, "Set white");
    }
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(0);
    fireEvent.change(input, { target: { value: "155" } });
    submit(picker, "Set white");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(
      core.posts.map(({ entityId, body }) => [entityId, body])
    ).toStrictEqual([
      ["ent_colortemp", { operation: "set", parameters: { value: 155 } }],
    ]);
  });

  it("keeps an unfinished RGB draft on blur and leaves IME confirmation to the field", async () => {
    const core = await mount([
      entity("colorhs", { active: true, hue: 120, saturation: 100 }),
    ]);
    const picker = open();
    const red = within(picker).getByRole("textbox", { name: "R" });
    fireEvent.change(red, { target: { value: "128." } });
    fireEvent.blur(red);
    expect(red).toHaveProperty("value", "128.");
    submit(picker, "Set RGB");
    const hex = within(picker).getByRole("textbox", { name: "Hex" });
    fireEvent.compositionStart(hex);
    fireEvent.input(hex, { target: { value: "#0000FF" } });
    fireEvent.keyDown(hex, { key: "Enter", isComposing: true });
    fireEvent.compositionEnd(hex, { data: "#0000FF" });
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(0);
    expect(hex).toHaveProperty("value", "#0000FF");
    submit(picker, "Set hex");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(
      core.posts.map(({ entityId, body }) => [entityId, body])
    ).toStrictEqual([
      [
        "ent_colorhs",
        { operation: "set", parameters: { hue: 240, saturation: 100 } },
      ],
    ]);
  });

  it("keeps native RGB values exact and shares pending state after the picker closes", async () => {
    const core = await mount([
      entity("colorrgb", { active: true, red: 255, green: 0, blue: 0 }),
    ]);
    const picker = open();
    for (const [label, value] of [
      ["R", "128"],
      ["G", "32"],
      ["B", "16"],
    ]) {
      fireEvent.change(within(picker).getByRole("textbox", { name: label }), {
        target: { value },
      });
    }
    submit(picker, "Set RGB");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(core.posts[0].body.parameters).toStrictEqual({
      red: 128,
      green: 32,
      blue: 16,
    });
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(
      screen.getByRole("button", { name: "Setting color… · Details" })
    ).toBeTruthy();
    await core.settle(0, 502);
    expect(screen.getByRole("alert").textContent).toContain("Color rejected");
    const reopened = open();
    expect(
      within(reopened).getByRole("textbox", { name: "R" }).getAttribute("value")
    ).toBe("255");
  });

  it("sends a hex value after a failed RGB attempt and shows the observed color", async () => {
    const core = await mount([
      entity("colorrgb", { active: true, red: 255, green: 0, blue: 0 }),
    ]);
    const picker = open();
    fireEvent.change(within(picker).getByRole("textbox", { name: "R" }), {
      target: { value: "128" },
    });
    fireEvent.change(within(picker).getByRole("textbox", { name: "G" }), {
      target: { value: "32" },
    });
    fireEvent.change(within(picker).getByRole("textbox", { name: "B" }), {
      target: { value: "16" },
    });
    submit(picker, "Set RGB");
    await act(() => vi.advanceTimersByTimeAsync(0));
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    await core.settle(0, 502);
    const reopened = open();
    fireEvent.change(within(reopened).getByRole("textbox", { name: "Hex" }), {
      target: { value: "#000000" },
    });
    submit(reopened, "Set hex");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(core.posts[1].body.parameters).toStrictEqual({
      red: 0,
      green: 0,
      blue: 0,
    });
    await core.settle(1);
    expect(within(reopened).queryByRole("alert")).toBeNull();
    expect(
      within(screen.getByRole("article")).getByText("RGB 0, 0, 0")
    ).toBeTruthy();
  });

  it("sends settled HS parameters to an inactive color Entity, never a separate mode Command", async () => {
    const core = await mount([
      temperature(),
      entity("colorhs", { active: false, hue: 359, saturation: 100 }),
    ]);
    const picker = open();
    fireEvent.click(within(picker).getByRole("radio", { name: "Color" }));
    const hue = within(picker).getByRole("slider", { name: "Hue" });
    keySteps(hue, "Home", "ArrowRight", "ArrowRight");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(
      core.posts.map((post) => [post.entityId, post.body.parameters])
    ).toStrictEqual([["ent_colorhs", { hue: 2, saturation: 100 }]]);
    await core.settle();
    expect(
      within(screen.getByRole("article")).queryByText(
        "Color temperature 370 mired"
      )
    ).toBeNull();
  });

  it.each([
    [
      { red: 255, green: 255, blue: 255 },
      { red: 0, green: 255, blue: 0 },
    ],
    [
      { red: 1, green: 1, blue: 1 },
      { red: 0, green: 1, blue: 0 },
    ],
  ])(
    "preserves selected hue when RGB cannot yet encode it: %j",
    async (initial, expected) => {
      const core = await mount([
        entity("colorrgb", { active: true, ...initial }),
      ]);
      const picker = open();
      const hue = within(picker).getByRole("slider", { name: "Hue" });
      keySteps(hue, ...Array.from({ length: 12 }, () => "PageUp"));
      expect(hue.getAttribute("aria-valuetext")).toBe("120°");
      fireEvent.blur(hue);
      await act(() => vi.advanceTimersByTimeAsync(0));
      expect(core.posts[0].body.parameters).toStrictEqual(initial);
      await core.settle();
      keySteps(
        within(picker).getByRole("slider", { name: "Saturation" }),
        "End"
      );
      await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
      expect(core.posts[1].body.parameters).toStrictEqual(expected);
      expect(core.posts).toHaveLength(2);
    }
  );

  it("uses the latest native hue even when both HS observations are white", async () => {
    const color = entity("colorhs", { active: true, hue: 110, saturation: 0 });
    const core = await mount([color]);
    const picker = within(open());
    const hue = picker.getByRole("slider", { name: "Hue" });
    keySteps(hue, "PageUp");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    await core.settle();
    await observeColor(color, { hue: 240, saturation: 0 });
    expect(hue.getAttribute("aria-valuetext")).toBe("240°");
    keySteps(picker.getByRole("slider", { name: "Saturation" }), "End");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(
      core.posts.map(({ entityId, body }) => [entityId, body])
    ).toStrictEqual([
      [
        "ent_colorhs",
        { operation: "set", parameters: { hue: 120, saturation: 0 } },
      ],
      [
        "ent_colorhs",
        { operation: "set", parameters: { hue: 240, saturation: 100 } },
      ],
    ]);
  });

  it("forgets RGB editing intent when an external color changes away and back", async () => {
    const white = { red: 255, green: 255, blue: 255 };
    const color = entity("colorrgb", { active: true, ...white });
    const core = await mount([color]);
    const picker = within(open());
    const hue = picker.getByRole("slider", { name: "Hue" });
    keySteps(hue, ...Array.from({ length: 12 }, () => "PageUp"));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    await core.settle();
    expect(hue.getAttribute("aria-valuetext")).toBe("120°");
    await observeColor(color, { red: 0, green: 0, blue: 255 });
    expect(hue.getAttribute("aria-valuetext")).toBe("240°");
    await observeColor(color, white);
    expect(hue.getAttribute("aria-valuetext")).toBe("0°");
    keySteps(picker.getByRole("slider", { name: "Saturation" }), "End");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts.map(({ body }) => body.parameters)).toStrictEqual([
      white,
      { red: 255, green: 0, blue: 0 },
    ]);
  });

  it("retains a quantized RGB hue while pending and drops it on rejection", async () => {
    const color = entity("colorrgb", {
      active: true,
      red: 1,
      green: 0,
      blue: 0,
    });
    const core = await mount([color]);
    const hue = within(open()).getByRole("slider", { name: "Hue" });
    keySteps(hue, ...Array.from({ length: 11 }, () => "PageUp"));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts[0].body.parameters).toStrictEqual({
      red: 0,
      green: 1,
      blue: 0,
    });
    expect(hue.getAttribute("aria-valuetext")).toBe("110°");
    await core.settle(0, 502);
    expect(hue.getAttribute("aria-valuetext")).toBe("0°");
    await observeColor(color, { red: 0, green: 1, blue: 0 });
    expect(hue.getAttribute("aria-valuetext")).toBe("120°");
  });

  it("sends an explicit observed white value even while the other mode is pending", async () => {
    const core = await mount([
      temperature(),
      entity("colorhs", { active: false, hue: 200, saturation: 80 }),
    ]);
    const picker = open();
    fireEvent.click(within(picker).getByRole("radio", { name: "Color" }));
    keySteps(within(picker).getByRole("slider", { name: "Hue" }), "PageUp");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    fireEvent.click(within(picker).getByRole("radio", { name: "White" }));
    submit(picker, "Set white");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(
      core.posts.map((post) => [post.entityId, post.body.parameters])
    ).toStrictEqual([
      ["ent_colorhs", { hue: 210, saturation: 80 }],
      ["ent_colortemp", { value: 370 }],
    ]);
  });

  it("has one accessible announcement owner while open and after closing", async () => {
    const core = await mount([
      entity("colorrgb", { active: true, red: 255, green: 0, blue: 0 }),
    ]);
    const picker = open();
    fireEvent.change(within(picker).getByRole("textbox", { name: "Hex" }), {
      target: { value: "#802010" },
    });
    submit(picker, "Set hex");
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(pendingColorStatuses()).toHaveLength(1);
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(pendingColorStatuses()).toHaveLength(1);
    await core.settle(0, 502);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    open();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
  });

  it("supports the hue slider Home key and rejects invalid exact entries without sending", async () => {
    const core = await mount([
      entity("colorhs", { active: true, hue: 359, saturation: 80 }),
    ]);
    const picker = open();
    keySteps(within(picker).getByRole("slider", { name: "Hue" }), "Home");
    expect(within(picker).getByText("Preview #FF3333")).toBeTruthy();
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts[0].body.parameters).toStrictEqual({
      hue: 0,
      saturation: 80,
    });
    await core.settle();
    fireEvent.change(within(picker).getByRole("textbox", { name: "Hex" }), {
      target: { value: "bad" },
    });
    submit(picker, "Set hex");
    fireEvent.change(within(picker).getByRole("textbox", { name: "R" }), {
      target: { value: "256" },
    });
    submit(picker, "Set RGB");
    expect(core.posts).toHaveLength(1);
  });

  it("leaves unavailable Entities controllable but disables disabled Entities", async () => {
    const color = entity("colorrgb", {
      active: true,
      red: 255,
      green: 0,
      blue: 0,
    });
    color.availability.status = "unavailable";
    await mount([color]);
    expect(
      (within(open()).getByRole("slider", { name: "Hue" }) as HTMLInputElement)
        .disabled
    ).toBeFalsy();
    cleanup();
    color.enabled = false;
    const core = await mount([color]);
    const picker = open();
    expect(
      (within(picker).getByRole("slider", { name: "Hue" }) as HTMLInputElement)
        .disabled
    ).toBeTruthy();
    expect(within(picker).getByText("This Entity is disabled.")).toBeTruthy();
    expect(core.posts).toHaveLength(0);
  });

  it("uses the established modal phone sheet and omits the trigger without color support", async () => {
    await mount([entity("colorxy", undefined)]);
    expect(screen.queryByRole("button", { name: /Adjust/u })).toBeNull();
    cleanup();
    phoneLayout();
    await mount([temperature()]);
    const picker = await openSheet();
    expect(picker.getAttribute("aria-modal")).toBe("true");
    expect(picker.dataset.presentation).toBe("sheet");
    expect(within(picker).queryByRole("radio", { name: "Color" })).toBeNull();
  });

  it("cancels a sheet drag without sending or retaining a stale color preview", async () => {
    phoneLayout();
    const core = await mount([
      entity("colorhs", { active: true, hue: 210, saturation: 64 }),
    ]);
    const sheet = await openSheet();
    const picker = within(sheet);
    const slider = picker.getByRole("slider", { name: "Saturation" });
    const track = slider.closest('[data-slot="slider-track"]');
    if (!track) {
      throw new Error("Missing saturation track");
    }
    vi.spyOn(track, "getBoundingClientRect").mockReturnValue(
      new DOMRect(0, 0, 100, 4)
    );
    const touch = {
      pointerId: 2,
      pointerType: "touch",
      button: 0,
      buttons: 1,
      isPrimary: true,
      clientY: 2,
    };
    fireEvent.pointerDown(track, { ...touch, clientX: 50 });
    fireEvent.pointerMove(track, { ...touch, clientX: 0 });
    await act(() => vi.advanceTimersToNextFrame());
    expect(picker.getByText("Preview #FFFFFF")).toBeTruthy();
    fireEvent.pointerCancel(track, { ...touch, clientX: 0 });
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(0);
    expect(screen.getByRole("dialog", { name: "Light color" })).toBe(sheet);
    expect(picker.getByText("Preview #5CADFF")).toBeTruthy();
    expect(picker.getByRole("textbox", { name: "Hex" })).toHaveProperty(
      "value",
      "#5CADFF"
    );
  });

  it("places the wheel beside On and leaves the swatch passive", async () => {
    await mount([temperature()]);
    const article = screen.getByRole("article");
    const row = requireElement(article, '[data-slot="light"]');
    expect(
      within(row).getByRole("button", { name: /Adjust/u }).parentElement
        ?.previousElementSibling?.textContent
    ).toBe("On");
    expect(row.querySelector('[data-slot="light-swatch"]')?.tagName).toBe(
      "SPAN"
    );
    expect(row.querySelector('[data-slot="color-wheel-icon"]')).toBeTruthy();
  });

  it("shows brightness once and reuses the feedback rows", async () => {
    await mount([temperature()]);
    const article = screen.getByRole("article");
    expect(within(article).getAllByText("64 %")).toHaveLength(1);
    expect(
      article.querySelectorAll('[data-slot="control-status"]')
    ).toHaveLength(2);
    expect(
      article.querySelector(
        '[data-slot="brightness-control"] [data-light-feedback]'
      )
    ).toBeTruthy();
  });

  it("retains the observed brightness without a slider and reuses the power feedback row", async () => {
    await mount([temperature()], 1, false);
    const article = screen.getByRole("article");
    expect(within(article).getByText("64 %")).toBeTruthy();
    expect(within(article).queryByRole("slider")).toBeNull();
    expect(
      article.querySelectorAll('[data-slot="control-status"]')
    ).toHaveLength(1);
  });

  it("summarizes concurrent brightness, white and color requests in one existing row", async () => {
    const core = await mount([
      temperature(),
      entity("colorhs", { active: false, hue: 200, saturation: 80 }),
    ]);
    setBrightnessTo40();
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    const picker = open();
    fireEvent.change(
      within(picker).getByRole("textbox", { name: /Exact value/u }),
      { target: { value: "250" } }
    );
    submit(picker, "Set white");
    fireEvent.click(within(picker).getByRole("radio", { name: "Color" }));
    keySteps(within(picker).getByRole("slider", { name: "Hue" }), "PageUp");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(3);
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(
      screen.getByRole("button", { name: "3 pending · Details" })
    ).toBeTruthy();
    await core.settle(1, 502);
    expect(screen.getByRole("alert").textContent).toBe(
      "1 failed · 2 pending · Details"
    );
    expect(
      screen
        .getByRole("article")
        .querySelectorAll('[data-slot="control-status"]')
    ).toHaveLength(2);
  });

  it("opens details for concurrent pending and failed requests", async () => {
    const core = await mount([
      temperature(),
      entity("colorhs", { active: false, hue: 200, saturation: 80 }),
    ]);
    setBrightnessTo40();
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    const picker = open();
    fireEvent.change(
      within(picker).getByRole("textbox", { name: /Exact value/u }),
      { target: { value: "250" } }
    );
    submit(picker, "Set white");
    fireEvent.click(within(picker).getByRole("radio", { name: "Color" }));
    keySteps(within(picker).getByRole("slider", { name: "Hue" }), "PageUp");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    await core.settle(1, 502);
    fireEvent.click(
      screen.getByRole("button", { name: "1 failed · 2 pending · Details" })
    );
    const details = screen.getByRole("dialog", { name: "Light color" });
    expect(
      within(details).getByText("Setting brightness to 40 %…")
    ).toBeTruthy();
    expect(within(details).getByText("Setting color to #3399FF…")).toBeTruthy();
    expect(within(details).getByRole("alert").textContent).toBe(
      "White: The light rejected the change."
    );
    expect(screen.getAllByRole("alert")).toHaveLength(1);
  });

  it("keeps power failures in their original reservation and in phone picker details", async () => {
    phoneLayout();
    const core = await mount([temperature()]);
    fireEvent.click(screen.getByRole("switch", { name: "Lamp power" }));
    await act(() => vi.advanceTimersByTimeAsync(0));
    const picker = await openSheet();
    expect(within(picker).getByText("Turning off…")).toBeTruthy();
    expect(
      screen
        .getAllByRole("status")
        .filter((el) => el.textContent === "Turning off…")
    ).toHaveLength(1);
    await core.settle(0, 502);
    expect(within(picker).getByRole("alert").textContent).toBe(
      "Power: The light rejected the change."
    );
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(
      screen.getByRole("button", { name: "Power rejected · Details" })
    ).toBeTruthy();
  });

  it("initializes the active color tab when opening from feedback rather than the wheel", async () => {
    const white = temperature();
    white.state = {
      value: { active: false, value: 370 },
      observed_at: at,
      observation_id: "obs_colortemp",
    };
    await mount([
      white,
      entity("colorhs", { active: true, hue: 200, saturation: 80 }),
    ]);
    setBrightnessTo40();
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    fireEvent.click(
      screen.getByRole("button", { name: "Setting brightness… · Details" })
    );
    expect(
      within(screen.getByRole("dialog"))
        .getByRole("radio", { name: "Color" })
        .getAttribute("aria-checked")
    ).toBe("true");
  });

  it("uses a wheel indicator rather than adding a feedback row when only color is writable", async () => {
    const core = await mount([temperature()], 1, false, false);
    expect(
      screen
        .getByRole("article")
        .querySelectorAll('[data-slot="control-status"]')
    ).toHaveLength(0);
    const picker = open();
    fireEvent.change(
      within(picker).getByRole("textbox", { name: /Exact value/u }),
      { target: { value: "250" } }
    );
    submit(picker, "Set white");
    await act(() => vi.advanceTimersByTimeAsync(0));
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    expect(screen.getByText("Pending")).toBeTruthy();
    await core.settle(0, 502);
    expect(screen.getByText("Failed")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toBe("White rejected");
    expect(
      screen
        .getByRole("article")
        .querySelectorAll('[data-slot="control-status"]')
    ).toHaveLength(0);
  });

  it("describes the trigger with the failure without nesting the alert", async () => {
    const core = await mount([temperature()], 1, false, false);
    const picker = open();
    fireEvent.change(
      within(picker).getByRole("textbox", { name: /Exact value/u }),
      { target: { value: "250" } }
    );
    submit(picker, "Set white");
    await act(() => vi.advanceTimersByTimeAsync(0));
    fireEvent.click(
      within(picker).getByRole("button", { name: "Close color picker" })
    );
    await core.settle(0, 502);
    const trigger = screen.getByRole("button", { name: /Lamp: Adjust/u });
    const describedBy = trigger.getAttribute("aria-describedby") ?? "";
    expect(document.querySelector(`[id="${describedBy}"]`)?.textContent).toBe(
      "White rejected"
    );
    expect(trigger.contains(screen.getByRole("alert"))).toBeFalsy();
    expect(within(open()).getByRole("alert").textContent).toBe(
      "White: The light rejected the change."
    );
  });
});
