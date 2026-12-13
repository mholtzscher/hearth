import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it } from "vitest";

import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "./collapsible.tsx";
import { Input } from "./input.tsx";

describe(Collapsible, () => {
  afterEach(cleanup);

  it("lets an agent discover and open a disclosure by its trigger name", async () => {
    const agent = createAgent();
    render(
      <Collapsible>
        <CollapsibleTrigger>Exact definition</CollapsibleTrigger>
        <CollapsiblePanel>Hallway lights</CollapsiblePanel>
      </Collapsible>
    );
    const control = agent
      .snapshot()
      .find((entry) => entry.label === "Exact definition");
    expect(control?.actions).toContain("setOpen");
    const result = await agent.act({
      steps: [{ ref: "Exact definition", action: "setOpen", args: [true] }],
    });
    expect(result.ok).toBeTruthy();
    await expect(screen.findByText("Hallway lights")).resolves.toBeTruthy();
  });

  it("keeps an invalid draft when Find reveals the closed panel", async () => {
    render(
      <Collapsible defaultOpen>
        <CollapsibleTrigger>Trigger settings</CollapsibleTrigger>
        <CollapsiblePanel hiddenUntilFound keepMounted>
          Invalid trigger JSON
          <Input aria-label="Trigger JSON" aria-invalid />
        </CollapsiblePanel>
      </Collapsible>
    );
    const trigger = screen.getByRole("button", { name: "Trigger settings" });
    const field = screen.getByRole("textbox", { name: "Trigger JSON" });
    fireEvent.change(field, { target: { value: '{"kind":' } });
    fireEvent.click(trigger);
    const panel = screen.getByText("Invalid trigger JSON");
    await waitFor(() =>
      expect(panel.getAttribute("hidden")).toBe("until-found")
    );
    fireEvent(panel, new Event("beforematch", { bubbles: true }));
    await waitFor(() =>
      expect(trigger.getAttribute("aria-expanded")).toBe("true")
    );
    expect(screen.getByRole("textbox", { name: "Trigger JSON" })).toBe(field);
    expect(screen.getByDisplayValue('{"kind":')).toBe(field);
  });
});
