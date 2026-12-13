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

import {
  deviceId as fixtureDeviceId,
  entityId,
  fixtureEntity,
} from "../../../../.storybook/fixtures";
import { KEYBOARD_SETTLE_MS } from "../../../components/level-slider";
import { BoundDevice } from "../cards/device/device";
import { ViewDataProvider } from "../data/provider";

const deviceId = fixtureDeviceId(2);
const powerId = entityId(14);
const brightnessId = entityId(13);

const brightnessTrack = (slider: HTMLElement) => {
  const track = slider.closest<HTMLElement>('[data-slot="slider-track"]');
  if (!track) {
    throw new Error("Missing brightness track");
  }
  vi.spyOn(track, "getBoundingClientRect").mockReturnValue(
    new DOMRect(1, 0, 99, 64)
  );
  return track;
};

const pointer = (clientX: number) => ({
  clientX,
  clientY: 32,
  pointerId: 1,
  pointerType: "mouse",
  isPrimary: true,
  button: 0,
  buttons: 1,
});

const setValue = (id: string, value: boolean | number) => ({
  entityId: id,
  body: { operation: "set", parameters: { value } },
  respond: expect.any(Function),
});

interface Light {
  on: boolean;
  level: number | null;
  observedAt: string;
  powerSupport?: unknown;
  powerEnabled?: boolean;
  brightnessEnabled?: boolean;
  xy?: boolean;
  canonical?: { on: boolean; level: number; fail?: boolean };
}
interface Post {
  entityId: string;
  body: { operation: string; parameters: { value: unknown } };
  respond: (response: Response) => void;
}

/**
 * A Core that serves one light and holds each Command until the test answers
 * it. Answering with a satisfied outcome first applies the value, as Core does.
 */
const fakeCore = (light: Light) => {
  const posts: Post[] = [];
  const gets: string[] = [];
  const power = fixtureEntity(14);
  const brightness = fixtureEntity(13);
  const device = (canonical: boolean) => ({
    id: deviceId,
    name: "Lamp",
    next_entity_cursor: null,
    entities: [
      {
        ...power,
        enabled: light.powerEnabled ?? power.enabled,
        support: light.powerSupport ?? power.support,
        state: {
          value: canonical && light.canonical ? light.canonical.on : light.on,
          observed_at: light.observedAt,
        },
      },
      {
        ...brightness,
        enabled: light.brightnessEnabled ?? brightness.enabled,
        state:
          light.level === null
            ? null
            : {
                value:
                  canonical && light.canonical
                    ? light.canonical.level
                    : light.level,
                observed_at: light.observedAt,
              },
      },
      ...(light.xy
        ? [
            {
              id: "ent_color",
              type: "hearth.colorxy/v1",
              name: "Color",
              enabled: true,
              availability: { status: "available" },
              support: {},
              quantities: {
                "/x": {
                  unit: canonical ? "10*-4" : "1",
                  label: canonical ? "10*-4" : "",
                  fraction_digits: canonical ? 0 : 4,
                },
                "/y": {
                  unit: canonical ? "10*-4" : "1",
                  label: canonical ? "10*-4" : "",
                  fraction_digits: canonical ? 0 : 4,
                },
              },
              state: {
                value: canonical
                  ? { active: true, x: 3127, y: 3290 }
                  : { active: true, x: 0.3127, y: 0.329 },
                observation_id: "obs_color",
                observed_at: light.observedAt,
              },
            },
          ]
        : []),
    ],
  });
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    for (const id of [powerId, brightnessId]) {
      if (method === "POST" && url === `/v1/entities/${id}/commands`) {
        const pending = Promise.withResolvers<Response>();
        posts.push({
          entityId: id,
          body: JSON.parse(String(init?.body)),
          respond: pending.resolve,
        });
        return pending.promise;
      }
    }
    const path = `/v1/devices/${deviceId}?entity_limit=200`;
    const canonical = url === `${path}&units=canonical`;
    if (method !== "GET" || (url !== path && !canonical)) {
      expect.soft(`${method} ${url}`).toBe(`GET ${path}`);
      throw new Error(`Unexpected request: ${method} ${url}`);
    }
    gets.push(url);
    if (canonical && light.canonical?.fail) {
      return Promise.resolve(Response.json({}, { status: 503 }));
    }
    return Promise.resolve(Response.json(device(canonical)));
  });
  const satisfy = (post: Post) => {
    if (post.entityId === powerId) {
      light.on = post.body.parameters.value as boolean;
    } else if (post.entityId === brightnessId) {
      light.level = post.body.parameters.value as number;
    } else {
      throw new Error(`Unknown Entity ${post.entityId}`);
    }
    light.observedAt = new Date(
      Date.parse(light.observedAt) + 1000
    ).toISOString();
    post.respond(
      Response.json({
        command_id: "cmd",
        status: "satisfied",
        observation_id: "obs",
        value: post.body.parameters.value,
      })
    );
  };
  const fail = (post: Post, status: number) =>
    post.respond(
      Response.json({ title: "Problem", status, detail: "detail" }, { status })
    );
  return { posts, gets, satisfy, fail };
};

/** The text of every control status line on screen; idle lines are empty. */
const statuses = () =>
  screen
    .getAllByRole("status")
    .map((status) => status.textContent)
    .filter(Boolean);
const flush = () => act(() => vi.advanceTimersByTimeAsync(0));

/** Rendered under StrictMode, as the app is. The queue unit tests cover reuse after disposal. */
const renderLight = async (cards = 1) => {
  render(
    <StrictMode>
      <ViewDataProvider>
        {Array.from({ length: cards }, (_, i) => (
          <BoundDevice
            key={i}
            device={{ kind: "device", device_id: deviceId }}
          />
        ))}
      </ViewDataProvider>
    </StrictMode>,
    { wrapper: MemoryRouter }
  );
  await flush();
};

const rows = () => [
  ...document.querySelectorAll('[data-slot="control-status"]'),
];
describe("Device light controls", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-06T10:00:30Z"));
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("offers a power switch and a brightness slider for a light whose Entities support set", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    expect(power.getAttribute("aria-checked")).toBe("false");
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    expect(slider.getAttribute("aria-valuetext")).toBe("64 %");
    expect(slider.getAttribute("min")).toBe("1");
    expect(
      core.gets.some((url) => url.includes("units=canonical"))
    ).toBeFalsy();
    // The slider states the level, so the detail line doesn't repeat it.
    expect(screen.queryByText(/Brightness 64 %/u)).toBeNull();
  });

  it("lets an agent send a brightness Command by name", async () => {
    const agent = createAgent();
    const core = fakeCore({
      on: true,
      level: 40,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    expect(agent.snapshot()).toContainEqual(
      expect.objectContaining({
        component: "slider",
        label: "Lamp brightness",
        actions: ["setValue"],
      })
    );
    const { pending } = await act(() => ({
      pending: agent.act({
        steps: [{ ref: "Lamp brightness", action: "setValue", args: [75] }],
      }),
    }));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    const result = await pending;
    expect(result.ok).toBeTruthy();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 75)]);
  });

  it("uses displayed power and brightness while a canonical color read is stale", async () => {
    const light: Light = {
      on: true,
      level: 75,
      observedAt: "2026-11-06T10:00:00Z",
      xy: true,
      canonical: { on: false, level: 25 },
    };
    const core = fakeCore(light);
    await renderLight();
    expect(
      core.gets.some((url) => url.includes("units=canonical"))
    ).toBeTruthy();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    expect(power.getAttribute("aria-checked")).toBe("true");
    expect(slider.getAttribute("aria-valuetext")).toBe("75 %");
  });

  it("keeps displayed power and brightness and explains a failed canonical read", async () => {
    const light: Light = {
      on: true,
      level: 75,
      observedAt: "2026-11-06T10:00:00Z",
      xy: true,
      canonical: { on: false, level: 25 },
    };
    fakeCore(light);
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    light.canonical = { on: false, level: 25, fail: true };
    light.level = 80;
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(power.getAttribute("aria-checked")).toBe("true");
    expect(slider.getAttribute("aria-valuetext")).toBe("80 %");
    expect(
      screen.getByText(/Couldn't load canonical light State/u)
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Color preview unavailable; canonical reading is missing or out of date."
      )
    ).toBeTruthy();
  });

  it("sends Commands after a canonical color read fails", async () => {
    const light: Light = {
      on: true,
      level: 75,
      observedAt: "2026-11-06T10:00:00Z",
      xy: true,
      canonical: { on: false, level: 25 },
    };
    const core = fakeCore(light);
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    light.canonical = { on: false, level: 25, fail: true };
    light.level = 80;
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    fireEvent.click(power);
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, false)]);
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(25));
    fireEvent.pointerUp(track, pointer(25));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toStrictEqual([
      setValue(powerId, false),
      setValue(brightnessId, 25),
    ]);
  });

  it("leaves out a switch the power Entity doesn't support, and disables one for a disabled Entity", async () => {
    fakeCore({
      on: true,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
      powerSupport: { state: {}, operations: {} },
    });
    await renderLight();
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.getByRole("slider")).toBeTruthy();
    cleanup();
    fakeCore({
      on: true,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
      powerEnabled: false,
    });
    await renderLight();
    expect(
      (screen.getByRole("switch") as HTMLButtonElement).disabled
    ).toBeTruthy();
  });

  it("sends no Command while rendering and refreshing", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    await act(() => vi.advanceTimersByTimeAsync(35_000));
    expect(core.gets.length).toBeGreaterThan(1);
    expect(core.posts).toHaveLength(0);
  });

  it("shows a press as requested before a fresh read confirms it", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    fireEvent.click(power);
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, true)]);
    expect(power.getAttribute("aria-checked")).toBe("true");
    expect(statuses()).toStrictEqual(["Turning on…"]);
    expect(screen.getByText("Off")).toBeTruthy();
  });

  it("returns to observed State after a fresh read confirms the change", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    fireEvent.click(power);
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, true)]);
    const reads = core.gets.length;
    core.satisfy(core.posts[0]);
    await flush();
    await flush();
    expect(core.gets.length).toBeGreaterThan(reads);
    expect(screen.getByText("On")).toBeTruthy();
    expect(statuses()).toStrictEqual([]);
    expect(power.getAttribute("aria-checked")).toBe("true");
  });

  it("rolls back a cancelled drag and commits a track press only once", async () => {
    const core = fakeCore({
      on: true,
      level: 40,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(75));
    expect(slider.getAttribute("aria-valuetext")).toBe("75 %");
    fireEvent.pointerCancel(track, pointer(75));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(slider.getAttribute("aria-valuetext")).toBe("40 %");
    expect(core.posts).toHaveLength(0);
    fireEvent.pointerDown(track, pointer(60));
    fireEvent.pointerUp(track, pointer(60));
    fireEvent.blur(slider);
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toStrictEqual([setValue(brightnessId, 60)]);
    expect(
      screen
        .getByRole("group", { name: "Lamp brightness" })
        .getAttribute("aria-busy")
    ).toBe("true");
  });

  it("restores observed zero without a Command when Escape cancels a drag", async () => {
    const core = fakeCore({
      on: false,
      level: 0,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    expect(slider.getAttribute("aria-valuetext")).toBe("0 %");
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(50));
    expect(slider.getAttribute("aria-valuetext")).toBe("50 %");
    fireEvent.keyDown(slider, { key: "Escape" });
    fireEvent.pointerUp(track, pointer(50));
    expect(slider.getAttribute("aria-valuetext")).toBe("0 %");
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(0);
  });

  it.each([null, 0])(
    "ignores PageDown and ArrowDown at the minimum from %s",
    async (level) => {
      const core = fakeCore({
        on: false,
        level,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const slider = screen.getByRole("slider", { name: "Lamp brightness" });
      const shown = level === null ? "No value" : "0 %";
      for (const key of ["PageDown", "ArrowDown"]) {
        fireEvent.keyDown(slider, { key });
        fireEvent.keyUp(slider, { key });
        expect(slider.getAttribute("aria-valuetext")).toBe(shown);
      }
      fireEvent.blur(slider);
      await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
      expect(core.posts).toHaveLength(0);
    }
  );

  it("sends only positive brightness on blur after keyboard steps", async () => {
    const core = fakeCore({
      on: false,
      level: 0,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    fireEvent.keyDown(slider, { key: "End" });
    expect(slider.getAttribute("aria-valuetext")).toBe("100 %");
    fireEvent.keyDown(slider, { key: "ArrowLeft", shiftKey: true });
    expect(slider.getAttribute("aria-valuetext")).toBe("90 %");
    fireEvent.keyDown(slider, { key: "PageDown" });
    expect(slider.getAttribute("aria-valuetext")).toBe("80 %");
    fireEvent.keyDown(slider, { key: "Home" });
    expect(slider.getAttribute("aria-valuetext")).toBe("1 %");
    fireEvent.blur(slider);
    await flush();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 1)]);
  });

  it.each(["track", "outside"])(
    "sends one brightness Command on release (%s)",
    async (release) => {
      const core = fakeCore({
        on: true,
        level: 40,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const slider = screen.getByRole("slider", { name: "Lamp brightness" });
      const track = brightnessTrack(slider);
      fireEvent.pointerDown(track, pointer(60));
      fireEvent.pointerMove(track, pointer(75));
      await act(() => vi.advanceTimersToNextFrame());
      await flush();
      expect(core.posts).toHaveLength(0);
      expect(slider.getAttribute("aria-valuetext")).toBe("75 %");
      const target = release === "track" ? track : document.body;
      fireEvent.pointerUp(target, pointer(75));
      await flush();
      expect(core.posts).toStrictEqual([setValue(brightnessId, 75)]);
      expect(statuses()).toStrictEqual(["Setting brightness to 75 %…"]);
    }
  );

  it.each([1, 40])(
    "commits a fast drag from %i before the next frame and accepts keys",
    async (start) => {
      const core = fakeCore({
        on: false,
        level: null,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const slider = screen.getByRole("slider", { name: "Lamp brightness" });
      const track = brightnessTrack(slider);
      fireEvent.pointerDown(track, pointer(start));
      fireEvent.pointerMove(track, pointer(65));
      fireEvent.pointerUp(track, pointer(65));
      await act(() => vi.advanceTimersToNextFrame());
      await flush();
      expect(core.posts).toStrictEqual([setValue(brightnessId, 65)]);
      expect(slider.getAttribute("aria-valuetext")).toBe("65 %");
      fireEvent.keyDown(slider, { key: "ArrowRight" });
      fireEvent.keyUp(slider, { key: "ArrowRight" });
      expect(slider.getAttribute("aria-valuetext")).toBe("66 %");
    }
  );

  it.each([
    { final: 40, commands: [] },
    { final: 65, commands: [setValue(brightnessId, 65)] },
  ])(
    "uses the release level $final and skips unchanged brightness",
    async ({ final, commands }) => {
      const core = fakeCore({
        on: true,
        level: 40,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const slider = screen.getByRole("slider", { name: "Lamp brightness" });
      const track = brightnessTrack(slider);
      fireEvent.pointerDown(track, pointer(40));
      fireEvent.pointerMove(track, pointer(75));
      await act(() => vi.advanceTimersToNextFrame());
      expect(slider.getAttribute("aria-valuetext")).toBe("75 %");
      expect(core.posts).toHaveLength(0);
      // Native input can run microtasks between React's root listener and
      // the document listener. Synthetic dispatch normally skips that checkpoint.
      const tasks: (() => void)[] = [];
      const microtasks = vi
        .spyOn(globalThis, "queueMicrotask")
        .mockImplementation((task) => {
          tasks.push(task);
        });
      const checkpoint = () => {
        microtasks.mockRestore();
        for (const task of tasks) {
          task();
        }
      };
      document.body.addEventListener("pointerup", checkpoint, { once: true });
      fireEvent.pointerMove(track, pointer(final));
      fireEvent.pointerUp(track, pointer(final));
      fireEvent.blur(slider);
      await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
      expect(core.posts).toStrictEqual(commands);
      expect(slider.getAttribute("aria-valuetext")).toBe(`${final} %`);
    }
  );

  it("sends one brightness Command after keyboard steps settle", async () => {
    const core = fakeCore({
      on: true,
      level: 40,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(60));
    fireEvent.pointerMove(track, pointer(75));
    await act(() => vi.advanceTimersToNextFrame());
    await flush();
    fireEvent.pointerUp(track, pointer(75));
    await flush();
    core.satisfy(core.posts[0]);
    await flush();
    await flush();

    for (let step = 0; step < 5; step += 1) {
      fireEvent.keyDown(slider, { key: "ArrowUp" });
      fireEvent.keyUp(slider, { key: "ArrowUp" });
    }
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS - 1));
    expect(core.posts).toHaveLength(1);
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(core.posts).toStrictEqual([
      setValue(brightnessId, 75),
      setValue(brightnessId, 80),
    ]);
  });

  it.each(["PageUp", "ArrowRight"])(
    "ignores %s during a drag and sends nothing after cancellation",
    async (key) => {
      const core = fakeCore({
        on: true,
        level: 40,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const slider = screen.getByRole("slider", { name: "Lamp brightness" });
      const track = brightnessTrack(slider);
      fireEvent.pointerDown(track, pointer(60));
      fireEvent.keyDown(slider, { key });
      fireEvent.keyUp(slider, { key });
      await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
      expect(core.posts).toHaveLength(0);
      expect(slider.getAttribute("aria-valuetext")).toBe("60 %");
      fireEvent.pointerCancel(track, pointer(60));
      await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
      expect(core.posts).toHaveLength(0);
      expect(slider.getAttribute("aria-valuetext")).toBe("40 %");
    }
  );

  it("commits a keyboard draft on an unchanged press and accepts further keys", async () => {
    const core = fakeCore({
      on: true,
      level: 40,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    fireEvent.pointerDown(track, pointer(41));
    fireEvent.pointerUp(track, pointer(41));
    await flush();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 41)]);
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    expect(slider.getAttribute("aria-valuetext")).toBe("42 %");
  });

  it("requests the minimum from zero only on explicit primary release", async () => {
    const core = fakeCore({
      on: false,
      level: 0,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    fireEvent.focus(slider);
    fireEvent.blur(slider);
    fireEvent.pointerDown(track, { ...pointer(1), button: 2 });
    fireEvent.pointerUp(track, { ...pointer(1), button: 2 });
    fireEvent.pointerDown(track, pointer(1));
    expect(slider.getAttribute("aria-valuetext")).toBe("1 %");
    expect(core.posts).toHaveLength(0);
    fireEvent.pointerCancel(track, pointer(1));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(core.posts).toHaveLength(0);
    expect(slider.getAttribute("aria-valuetext")).toBe("0 %");
    fireEvent.pointerDown(track, pointer(1));
    fireEvent.pointerUp(track, pointer(1));
    await flush();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 1)]);
  });

  it("keeps an unchanged press when another pointer cancels", async () => {
    const core = fakeCore({
      on: false,
      level: 0,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    const touch = { ...pointer(70), pointerId: 2, pointerType: "touch" };
    fireEvent.pointerDown(track, pointer(1));
    fireEvent.pointerDown(track, touch);
    fireEvent.pointerCancel(track, touch);
    expect(slider.getAttribute("aria-valuetext")).toBe("1 %");
    expect(core.posts).toHaveLength(0);
    fireEvent.pointerUp(track, pointer(1));
    await flush();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 1)]);
  });

  it("ignores presses at the minimum when brightness is disabled", async () => {
    const core = fakeCore({
      on: false,
      level: 0,
      brightnessEnabled: false,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(1));
    fireEvent.pointerUp(track, pointer(1));
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS));
    expect(slider.getAttribute("aria-valuetext")).toBe("0 %");
    expect(core.posts).toHaveLength(0);
  });

  it("lets a drag replace keyboard steps that haven't settled", async () => {
    const core = fakeCore({
      on: true,
      level: 40,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const slider = screen.getByRole("slider", { name: "Lamp brightness" });
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    await act(() => vi.advanceTimersByTimeAsync(KEYBOARD_SETTLE_MS - 100));
    const track = brightnessTrack(slider);
    fireEvent.pointerDown(track, pointer(41));
    await act(() => vi.advanceTimersByTimeAsync(200));
    fireEvent.pointerMove(track, pointer(70));
    await act(() => vi.advanceTimersToNextFrame());
    expect(core.posts).toHaveLength(0);
    fireEvent.pointerUp(track, pointer(70));
    await flush();
    expect(core.posts).toStrictEqual([setValue(brightnessId, 70)]);
  });

  it("keeps each control's status row in place while a Command is pending", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const idle = rows();
    const unchanged = () => {
      for (const [index, row] of rows().entries()) {
        expect(row).toBe(idle[index]);
      }
    };
    expect(idle).toHaveLength(2);
    expect(idle.map((row) => row.textContent)).toStrictEqual(["", ""]);
    fireEvent.click(screen.getByRole("switch", { name: "Lamp power" }));
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, true)]);
    expect(rows()).toHaveLength(2);
    unchanged();
    expect(idle[0].textContent).toBe("Turning on…");
  });

  it("keeps each control's status row in place when a Command fails", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const idle = rows();
    const unchanged = () => {
      for (const [index, row] of rows().entries()) {
        expect(row).toBe(idle[index]);
      }
    };
    fireEvent.click(screen.getByRole("switch", { name: "Lamp power" }));
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, true)]);
    core.fail(core.posts[0], 502);
    await flush();
    expect(rows()).toHaveLength(2);
    unchanged();
    const alert = within(idle[0] as HTMLElement).getByRole("alert");
    expect(
      within(alert).getByText("The light rejected the change.")
    ).toBeTruthy();
  });

  it("sends the first press and then only the last of the presses made while it was pending", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight();
    const power = screen.getByRole("switch", { name: "Lamp power" });
    fireEvent.click(power);
    fireEvent.click(power);
    fireEvent.click(power);
    await flush();
    expect(core.posts).toHaveLength(1);
    core.satisfy(core.posts[0]);
    await flush();
    expect(core.posts).toStrictEqual([
      setValue(powerId, true),
      setValue(powerId, true),
    ]);
  });

  it.each([
    [502, "The light rejected the change."],
    [504, "The light didn't confirm in time. It may still change."],
    [503, "Couldn't reach the light. Its adapter or the light is offline."],
  ])(
    "names a %i failure until the next press and returns to observed State",
    async (status, text) => {
      const core = fakeCore({
        on: false,
        level: 64,
        observedAt: "2026-11-06T10:00:00Z",
      });
      await renderLight();
      const power = screen.getByRole("switch", { name: "Lamp power" });
      fireEvent.click(power);
      await flush();
      expect(core.posts).toStrictEqual([setValue(powerId, true)]);
      core.fail(core.posts[0], status);
      await flush();
      expect(within(screen.getByRole("alert")).getByText(text)).toBeTruthy();
      expect(power.getAttribute("aria-checked")).toBe("false");
      await act(() => vi.advanceTimersByTimeAsync(20_000));
      expect(within(screen.getByRole("alert")).getByText(text)).toBeTruthy();
      fireEvent.click(power);
      await flush();
      expect({
        posts: core.posts,
        alert: screen.queryByRole("alert"),
      }).toStrictEqual({
        posts: [setValue(powerId, true), setValue(powerId, true)],
        alert: null,
      });
    }
  );

  it("shares one control state between cards showing the same light", async () => {
    const core = fakeCore({
      on: false,
      level: 64,
      observedAt: "2026-11-06T10:00:00Z",
    });
    await renderLight(2);
    const cards = screen.getAllByRole("article");
    fireEvent.click(within(cards[0]).getByRole("switch"));
    await flush();
    expect(core.posts).toStrictEqual([setValue(powerId, true)]);
    for (const card of cards) {
      expect(
        within(card).getByRole("switch").getAttribute("aria-checked")
      ).toBe("true");
      expect(
        within(card)
          .getAllByRole("status")
          .some((status) => status.textContent === "Turning on…")
      ).toBeTruthy();
    }
  });
});
