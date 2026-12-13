import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { stubSheetLayout } from "../../../components/sheet-test-layout";
import { DataCard, StatusList } from "./data-card";
import { resetDeviceNames } from "./device-name";

const observedAt = "2026-11-04T19:40:00Z";
const sources = [{ entityId: "ent-temperature", label: "Temperature" }];

const respond = (names: Record<string, unknown>) =>
  vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
    const id = String(input).split("/").at(-1)?.split("?")[0] ?? "";
    const name = names[id];
    return Promise.resolve(
      name === undefined
        ? Response.json({ detail: "gone" }, { status: 404 })
        : Response.json({ id, name })
    );
  });
const open = () => {
  fireEvent.click(screen.getByRole("button", { name: "Source" }));
  return screen.findByRole("dialog", { name: "Reading details" });
};

const mount = (
  extra: Partial<Parameters<typeof DataCard>[0]> = {},
  fakeIntervals = false
) => {
  vi.useFakeTimers({
    toFake: fakeIntervals ? ["Date", "setInterval", "clearInterval"] : ["Date"],
  });
  vi.setSystemTime(new Date("2026-11-06T19:42:00Z"));
  return render(
    <DataCard
      title="Living room"
      status={[]}
      observedAt={observedAt}
      sources={sources}
      {...extra}
    >
      21.6 °C
    </DataCard>,
    { wrapper: MemoryRouter }
  );
};

describe("card source", () => {
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    resetDeviceNames();
  });

  describe("Device row", () => {
    const withDevice = [
      { entityId: "ent-temperature", label: "Temperature", deviceId: "dev-a" },
    ];

    it("links the fetched Device name to the Device page without reading before the sheet opens", async () => {
      const fetch = respond({ "dev-a": "Hallway lamp" });
      mount({ sources: withDevice });
      expect(fetch).not.toHaveBeenCalled();
      await open();
      const link = await screen.findByRole("link", { name: "Hallway lamp" });
      expect(link.getAttribute("href")).toBe("/devices/dev-a");
      expect(screen.getByText("dev-a")).toBeTruthy();
      expect(fetch).toHaveBeenCalledOnce();
      expect(String(fetch.mock.calls[0][0])).toBe(
        "/v1/devices/dev-a?entity_limit=1"
      );
    });

    it("falls back to Device details when the read fails or the name is empty", async () => {
      // A sibling Device whose name does load shows both reads have settled.
      const settled = {
        entityId: "ent-power",
        label: "Power",
        deviceId: "dev-b",
      };
      respond({ "dev-a": "  ", "dev-b": "Plug" });
      mount({ sources: [...withDevice, settled] });
      await open();
      await screen.findByRole("link", { name: "Plug" });
      const link = screen.getByRole("link", { name: "Device details" });
      expect(link.getAttribute("href")).toBe("/devices/dev-a");
      cleanup();
      resetDeviceNames();
      respond({ "dev-b": "Plug" });
      mount({ sources: [...withDevice, settled] });
      await open();
      await screen.findByRole("link", { name: "Plug" });
      expect(screen.getByRole("link", { name: "Device details" })).toBeTruthy();
    });

    it("shows no Device row for an Entity without a Device", async () => {
      const fetch = respond({});
      mount();
      await open();
      expect(screen.queryByText("Device")).toBeNull();
      expect(fetch).not.toHaveBeenCalled();
    });

    it("shows the row on each source and reads a shared Device once", async () => {
      const fetch = respond({ "dev-a": "Hallway lamp", "dev-b": "Plug" });
      mount({
        sources: [
          ...withDevice,
          { entityId: "ent-humidity", label: "Humidity", deviceId: "dev-a" },
          { entityId: "ent-power", label: "Power", deviceId: "dev-b" },
          { entityId: "ent-other", label: "Other" },
        ],
      });
      await open();
      await waitFor(() =>
        expect(
          screen.getAllByRole("link", { name: "Hallway lamp" })
        ).toHaveLength(2)
      );
      await screen.findByRole("link", { name: "Plug" });
      expect(screen.getAllByRole("link", { name: "Plug" })).toHaveLength(1);
      expect(screen.getAllByText("Device")).toHaveLength(3);
      expect(fetch).toHaveBeenCalledTimes(2);
    });

    it("does not read again when the sheet reopens", async () => {
      const fetch = respond({ "dev-a": "Hallway lamp" });
      mount({ sources: withDevice });
      await open();
      await screen.findByRole("link", { name: "Hallway lamp" });
      fireEvent.click(screen.getByRole("button", { name: "Close details" }));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      await open();
      await expect(
        screen.findByRole("link", { name: "Hallway lamp" })
      ).resolves.toBeTruthy();
      expect(fetch).toHaveBeenCalledOnce();
    });
  });

  it("shows only compact recency on the card", () => {
    mount();
    const card = screen.getByRole("article", { name: "Living room" });
    expect(
      within(card).getByText("Observed 2d ago").getAttribute("dateTime")
    ).toBe(observedAt);
    expect(screen.queryByRole("link", { name: "Temperature" })).toBeNull();
  });

  it("keeps exact dated evidence in the Source panel", async () => {
    mount();
    const card = screen.getByRole("article", { name: "Living room" });
    const panel = await open();
    // Without a native top layer the SDK moves the panel outside the card.
    expect(card.contains(panel)).toBe("showPopover" in HTMLElement.prototype);
    expect(panel.dataset.presentation).toBe("popover");
    expect(within(panel).getByText("Observed at")).toBeTruthy();
    expect(panel.querySelector("time")?.dateTime).toBe(observedAt);
    expect(panel.querySelector("time")?.textContent).toMatch(/2026/u);
  });

  it("links the Source evidence and marks the trigger expanded", async () => {
    mount();
    const card = screen.getByRole("article", { name: "Living room" });
    const trigger = within(card).getByRole("button", { name: "Source" });
    fireEvent.click(trigger);
    const panel = await screen.findByRole("dialog", {
      name: "Reading details",
    });
    expect(
      within(panel)
        .getByRole("link", { name: "Temperature" })
        .getAttribute("href")
    ).toBe("/entities/ent-temperature");
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(
      within(panel).getByRole("button", { name: "Close details" })
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(trigger));
  });

  it("merges caller classes onto the card frame", () => {
    mount({
      compactTimeLabel: true,
      className: "p-6",
      classNames: {
        body: "grid",
        footer: "gap-1",
        timeLabel: "hidden",
        sourceToggle: "px-2",
      },
    });
    const card = screen.getByRole("article", { name: "Living room" });
    expect(card.classList.contains("p-6")).toBeTruthy();
    expect(card.classList.contains("p-[18px]")).toBeFalsy();
    expect(
      card.querySelector('[data-slot="card-body"]')?.classList.contains("grid")
    ).toBeTruthy();
    expect(
      card
        .querySelector('[data-slot="card-footer"]')
        ?.classList.contains("gap-1")
    ).toBeTruthy();
    expect(
      card
        .querySelector('[data-slot="card-footer"]')
        ?.classList.contains("gap-3")
    ).toBeFalsy();
  });

  it("merges caller classes onto named slots", () => {
    mount({
      compactTimeLabel: true,
      classNames: {
        timeLabel: "hidden",
        sourceToggle: "px-2",
      },
    });
    const card = screen.getByRole("article", { name: "Living room" });
    expect(
      card
        .querySelector('[data-slot="card-time-label"]')
        ?.classList.contains("hidden")
    ).toBeTruthy();
    expect(
      within(card)
        .getByRole("button", { name: "Source" })
        .classList.contains("px-2")
    ).toBeTruthy();
  });

  it("adds caller classes to the status list and resolves display overrides", () => {
    render(
      <StatusList
        entries={[{ key: "unavailable", tone: "warn", text: "Unavailable" }]}
        className="grid"
      />
    );
    const list = screen.getByRole("list");
    expect(list.classList.contains("grid")).toBeTruthy();
    expect(list.classList.contains("flex")).toBeFalsy();
    expect(list.classList.contains("text-gray-9")).toBeTruthy();
    expect(within(list).getByRole("listitem").dataset.tone).toBe("warn");
  });

  it("advances recency while preserving the meaning of an oldest-reading footer", () => {
    mount(
      { observedAt: "2026-11-06T19:40:00Z", observedLabel: "Oldest reading" },
      true
    );
    expect(screen.getByText("Oldest 2m ago").getAttribute("aria-label")).toBe(
      "Oldest reading 2 minutes ago"
    );
    act(() => vi.advanceTimersByTime(60_000));
    expect(screen.getByText("Oldest 3m ago")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(screen.getByText("Oldest reading observed at")).toBeTruthy();
  });

  it("uses a modal sheet on phones and closes before guarded Source navigation", async () => {
    stubSheetLayout();
    vi.stubGlobal("matchMedia", () => ({
      matches: true,
      addEventListener() {},
      removeEventListener() {},
    }));
    mount({
      sourceExtra: <p>Each point averages samples in a 15-minute interval.</p>,
    });
    const panel = await open();
    expect(panel.getAttribute("aria-modal")).toBe("true");
    expect(panel.dataset.presentation).toBe("sheet");
    expect(within(panel).getByText(/15-minute/u)).toBeTruthy();
    fireEvent.click(within(panel).getByRole("link", { name: "Temperature" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("keeps Source-only cards usable without inventing an observation time", async () => {
    mount({
      observedAt: undefined,
      sourceExtra: <p>History interval and method</p>,
    });
    expect(screen.queryByText(/Observed/u)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    const panel = await screen.findByRole("dialog", { name: "Source details" });
    expect(within(panel).getByText("History interval and method")).toBeTruthy();
    expect(panel.querySelector("time")).toBeNull();
  });

  it("labels an invalid observation time without inventing recency", async () => {
    mount({ observedAt: "invalid" });
    expect(screen.getByText("Observation time unavailable")).toBeTruthy();
    const panel = await open();
    expect(within(panel).getByText("Unavailable")).toBeTruthy();
    expect(within(panel).queryByText("Observation age")).toBeNull();
  });
});
