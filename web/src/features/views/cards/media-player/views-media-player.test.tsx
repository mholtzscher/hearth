import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { entityId, fixtureNow } from "../../../../../.storybook/fixtures";
import {
  mediaPlayerEntities,
  playingTrack,
} from "../../../../../.storybook/media-player-fixtures";
import type { MediaPlayerFixture } from "../../../../../.storybook/media-player-fixtures";
import { pairedEntityResponse } from "../../../../../.storybook/paired-fixtures";
import { getBaseUrl, setBaseUrl } from "../../../../api/client";
import { ViewDataProvider } from "../../data/provider";
import { BoundMediaPlayer } from "./media-player";
import type { MediaPlayerProps } from "./schema";

const id = entityId(601);
const slot = (name: string) => document.querySelector(`[data-slot="${name}"]`);
const tick = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

const mount = async (
  fixture: Partial<MediaPlayerFixture> = {},
  layout?: MediaPlayerProps["layout"]
) => {
  const core = {
    state: playingTrack,
    observedAt: playingTrack.position_anchored_at,
    id,
    ...fixture,
  };
  const posts: unknown[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const request = `${init?.method ?? "GET"} ${input}`;
    const path = `${getBaseUrl()}/v1/entities/${id}`;
    if (
      request === `GET ${getBaseUrl()}/v1/devices/dev_fixture?entity_limit=1`
    ) {
      return Promise.resolve(
        Response.json({ id: "dev_fixture", name: "Living room" })
      );
    }
    if (request === `POST ${path}/commands`) {
      posts.push(JSON.parse(String(init?.body)));
      return Promise.resolve(
        Response.json({ command_id: "cmd", status: "dispatched" })
      );
    }
    if (request !== `GET ${path}`) {
      expect.soft(request).toBe(`GET ${path}`);
      throw new Error(`Unexpected request: ${request}`);
    }
    const { display, canonical } = mediaPlayerEntities(core);
    return Promise.resolve(
      Response.json(pairedEntityResponse(display, canonical))
    );
  });
  render(
    <MemoryRouter>
      <ViewDataProvider>
        <BoundMediaPlayer
          layout={layout}
          source={{
            kind: "entity-state",
            entity_id: id,
            entity_type: "hearth.mediaplayer/v1",
          }}
        />
      </ViewDataProvider>
    </MemoryRouter>
  );
  await tick();
  return { core, posts };
};

describe("MediaPlayer card", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(fixtureNow));
  });
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("advances the playhead each second", async () => {
    await mount();
    expect(slot("media-elapsed")?.textContent).toBe("2:28");
    await tick(1000);
    expect(slot("media-elapsed")?.textContent).toBe("2:29");
  });

  it("follows a corrected anchor and a newer track title", async () => {
    const { core } = await mount();
    core.state = {
      ...playingTrack,
      position_seconds: 40,
      position_anchored_at: new Date().toISOString(),
    };
    core.observedAt = core.state.position_anchored_at;
    await tick(10_000);
    expect(slot("media-elapsed")?.textContent).toBe("0:50");

    core.state = { ...core.state, title: "New track" };
    core.observedAt = new Date().toISOString();
    await tick(10_000);
    expect(slot("media-title")?.textContent).toBe("New track");
  });

  it("loads artwork from the configured Core and falls back when it fails", async () => {
    const base = "https://core.example";
    setBaseUrl(base);
    await mount();
    const artwork = slot("media-artwork");
    const image = artwork?.querySelector("img");
    expect(image?.getAttribute("src")).toContain(
      `${base}/v1/entities/${id}/artwork?v=`
    );
    if (!image) {
      throw new Error("Expected artwork");
    }
    fireEvent.error(image);
    expect(artwork?.querySelector("img")).toBeNull();
    expect(artwork?.querySelector("svg")).not.toBeNull();
  });

  it("retries failed artwork when a later track brings it back", async () => {
    const { core } = await mount();
    const artwork = slot("media-artwork");
    const first = artwork?.querySelector("img");
    if (!first) {
      throw new Error("Expected artwork");
    }
    fireEvent.error(first);
    expect(artwork?.querySelector("img")).toBeNull();
    core.state = {
      ...playingTrack,
      artwork_url: `${playingTrack.artwork_url}&size=256`,
    };
    await tick(10_000);
    expect(artwork?.querySelector("img")?.src).not.toBe(first.src);
    core.state = playingTrack;
    await tick(10_000);
    expect(artwork?.querySelector("img")?.src).toBe(first.src);
  });

  it("does not send unsupported playback requests", async () => {
    const { posts } = await mount({
      playbackStates: ["playing"],
      operations: ["set_playback"],
    });
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: "Play Living room",
    });
    expect(button.disabled).toBeTruthy();
    fireEvent.click(button);
    await tick();
    expect(posts).toHaveLength(0);
    expect(screen.queryByRole("button", { name: /next track/iu })).toBeNull();
    expect(screen.queryByRole("slider")).toBeNull();
  });

  it("commits the latest slider value after keyboard changes settle", async () => {
    const { posts } = await mount();
    const volume = screen.getByRole("slider", { name: "Living room volume" });
    const increase = () => {
      for (let step = 0; step < 3; step += 1) {
        fireEvent.keyDown(volume, { key: "ArrowRight" });
        fireEvent.keyUp(volume, { key: "ArrowRight" });
      }
    };
    increase();
    expect(slot("media-volume-value")?.textContent).toBe("45 %");
    await tick(250);
    increase();
    await tick(499);
    expect(posts).toHaveLength(0);
    await tick(1);
    expect(posts).toStrictEqual([
      { operation: "set_volume", parameters: { percent: 48 } },
    ]);
  });

  it("cancels a volume drag over a keyboard draft without a stale Command", async () => {
    const { posts } = await mount();
    const volume = screen.getByRole("slider", { name: "Living room volume" });
    const track = volume.closest<HTMLElement>('[data-slot="slider-track"]');
    if (!track) {
      throw new Error("Missing volume track");
    }
    vi.spyOn(track, "getBoundingClientRect").mockReturnValue(
      new DOMRect(0, 0, 100, 4)
    );
    const pointer = {
      clientX: 50,
      clientY: 2,
      pointerId: 1,
      pointerType: "mouse",
      isPrimary: true,
      button: 0,
      buttons: 1,
    };
    fireEvent.keyDown(volume, { key: "ArrowRight" });
    expect(slot("media-volume-value")?.textContent).toBe("43 %");
    fireEvent.pointerDown(track, pointer);
    expect(slot("media-volume-value")?.textContent).toBe("50 %");
    fireEvent.pointerCancel(track, pointer);
    await tick(500);
    expect(slot("media-volume-value")?.textContent).toBe("42 %");
    expect(posts).toHaveLength(0);
  });

  it("commits a pending volume draft on a stationary press but skips an unchanged volume", async () => {
    const { posts } = await mount({
      state: { ...playingTrack, volume_percent: 50 },
    });
    const slider = screen.getByRole("slider", { name: "Living room volume" });
    const thumb = slider.closest('[data-slot="slider-thumb"]');
    if (!thumb) {
      throw new Error("Missing volume thumb");
    }
    const pointer = {
      pointerId: 1,
      isPrimary: true,
      button: 0,
      pointerType: "mouse",
    };
    fireEvent.pointerDown(thumb, pointer);
    fireEvent.pointerUp(thumb, pointer);
    await tick();
    expect(posts).toHaveLength(0);
    fireEvent.keyDown(slider, { key: "PageUp" });
    fireEvent.pointerDown(thumb, pointer);
    fireEvent.pointerUp(thumb, pointer);
    await tick();
    expect(posts).toStrictEqual([
      { operation: "set_volume", parameters: { percent: 60 } },
    ]);
    await tick(500);
    expect(posts).toHaveLength(1);
  });

  it("does not seek backwards when the playhead advances during a stationary press", async () => {
    const { posts } = await mount();
    const seek = screen.getByRole("slider", {
      name: "Living room playback position",
    });
    const thumb = seek.closest('[data-slot="slider-thumb"]');
    if (!thumb) {
      throw new Error("Missing seek thumb");
    }
    const pointer = {
      pointerId: 1,
      isPrimary: true,
      button: 0,
      pointerType: "mouse",
    };
    fireEvent.pointerDown(thumb, pointer);
    await tick(1000);
    expect(slot("media-elapsed")?.textContent).toBe("2:29");
    fireEvent.pointerUp(thumb, pointer);
    await tick();
    expect(posts).toHaveLength(0);
  });

  it("lets an agent seek by name and displays the requested position until dispatch", async () => {
    const agent = createAgent();
    const { posts } = await mount();
    const label = "Living room playback position";
    expect(agent.snapshot()).toContainEqual(
      expect.objectContaining({
        component: "slider",
        label,
        actions: ["setValue"],
      })
    );
    const { pending } = await act(() => ({
      pending: agent.act({
        steps: [{ ref: label, action: "setValue", args: [45] }],
      }),
    }));
    await tick(499);
    expect(slot("media-elapsed")?.textContent).toBe("0:45");
    expect(posts).toHaveLength(0);
    await tick(1);
    const result = await pending;
    expect(result.ok).toBeTruthy();
    expect(posts).toStrictEqual([
      { operation: "seek", parameters: { position_seconds: 45 } },
    ]);
  });

  it("lets the tile playhead control and Source act independently", async () => {
    const { posts } = await mount({}, "tile");
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(posts).toHaveLength(0);
    fireEvent.click(
      screen.getByRole("button", { name: /Living room, playing/u })
    );
    await tick();
    expect(posts).toStrictEqual([
      { operation: "set_playback", parameters: { state: "paused" } },
    ]);
  });
});
