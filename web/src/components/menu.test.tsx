import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Menu, MenuContent, MenuItem, MenuTrigger } from "./menu";

const agent = createAgent();

describe(Menu, () => {
  afterEach(cleanup);

  it("lets an agent activate an action by name in a closed menu", async () => {
    const save = vi.fn<() => void>();
    render(
      <Menu>
        <MenuTrigger aria-label="More actions" />
        <MenuContent>
          <MenuItem
            ref={(item) => {
              // jsdom lacks the scrolling API used when the menu focuses an item.
              if (item) {
                Object.defineProperty(item, "scrollIntoView", {
                  configurable: true,
                  value: vi.fn<HTMLElement["scrollIntoView"]>(),
                });
              }
            }}
            onSelect={save}
          >
            Save as a new Automation
          </MenuItem>
        </MenuContent>
      </Menu>
    );

    const controls = agent.snapshot().filter((entry) => !entry.offPage);
    expect(controls.map((entry) => entry.label)).toContain("More actions");
    const result = await agent.act({
      steps: [
        {
          ref: "More actions",
          action: "press",
          args: ["Save as a new Automation"],
        },
      ],
    });
    expect(result).toMatchObject({ ok: true });
    expect(save).toHaveBeenCalledOnce();
    expect(screen.queryByRole("menu")).toBeNull();
  });
});
