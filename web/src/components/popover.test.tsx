import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it } from "vitest";

import { Popover, PopoverContent, PopoverTrigger } from "./popover";

const agent = createAgent();

describe(Popover, () => {
  afterEach(cleanup);

  it("names untitled settings from the trigger for agents and screen readers", async () => {
    render(
      <Popover>
        <PopoverTrigger aria-label="Connection settings" />
        <PopoverContent>Using the same origin</PopoverContent>
      </Popover>
    );
    const controls = agent
      .snapshot()
      .filter((entry) => !entry.offPage && entry.component !== "more");
    expect(controls.map((entry) => entry.label)).toStrictEqual([
      "Connection settings",
    ]);
    const result = await agent.act({
      steps: [{ ref: "Connection settings", action: "setOpen", args: [true] }],
    });
    expect(result).toMatchObject({ ok: true });
    await expect(
      screen.findByRole("dialog", { name: "Connection settings" })
    ).resolves.toBeTruthy();
  });
});
