import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { entityId } from "../../../../../.storybook/fixtures";
import { MediaPlayerEditor } from "./editor";
import type { MediaPlayerProps } from "./schema";

const source = (id: number): MediaPlayerProps["source"] => ({
  kind: "entity-state",
  entity_id: entityId(id),
  entity_type: "hearth.mediaplayer/v1",
});
const choices = [
  {
    id: entityId(1),
    name: "Speaker",
    type: "hearth.mediaplayer/v1",
    device_name: "Living room",
  },
  { id: entityId(2), name: "Kitchen", type: "hearth.mediaplayer/v1" },
  { id: entityId(3), name: "Temperature", type: "hearth.temperature/v1" },
];

describe("MediaPlayer editor", () => {
  afterEach(cleanup);

  it("defaults to Card and edits the layout independently of the speaker", async () => {
    const onChange = vi.fn<(value: MediaPlayerProps) => void>();
    render(
      <MediaPlayerEditor
        value={{ source: source(1) }}
        choices={choices}
        onChange={onChange}
      />
    );
    const layout = screen.getByRole("combobox", { name: "Layout" });
    expect(layout.textContent).toBe("Card");
    fireEvent.click(layout);
    fireEvent.click(await screen.findByRole("option", { name: "Tile" }));
    expect(onChange).toHaveBeenLastCalledWith({
      source: source(1),
      layout: "tile",
    });
  });

  it("keeps an existing missing source and offers only media players", async () => {
    const onChange = vi.fn<(value: MediaPlayerProps) => void>();
    render(
      <MediaPlayerEditor
        value={{ source: source(9), layout: "tile" }}
        choices={choices}
        onChange={onChange}
      />
    );
    const select = screen.getByRole("combobox", { name: "Speaker" });
    expect(select.textContent).toBe(`Existing source · ${entityId(9)}`);
    fireEvent.click(select);
    await expect(
      screen.findByRole("option", { name: "Living room · Speaker" })
    ).resolves.toBeTruthy();
    expect(screen.queryByRole("option", { name: "Temperature" })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: "Kitchen" }));
    expect(onChange).toHaveBeenLastCalledWith({
      source: source(2),
      layout: "tile",
    });
  });
});
