import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Outlook } from "./outlook";

describe(Outlook, () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("lets an agent select an upcoming date in the named day picker", async () => {
    vi.spyOn(Date, "now").mockReturnValue(new Date(2026, 10, 9, 10).getTime());
    const agent = createAgent();
    render(
      <Outlook
        label="Pollen"
        resource={{
          status: "ready",
          data: {
            observed_at: "2026-11-09T10:00:00Z",
            series: [{ key: "tree", name: "Tree" }],
            periods: [
              { date: "2026-11-09", cells: {} },
              { date: "2026-11-10", cells: {} },
            ],
          },
        }}
      />
    );
    expect(screen.getByRole("tab", { selected: true }).textContent).toMatch(
      /^Today/u
    );
    const result = await agent.act({
      steps: [{ ref: "Pollen days", action: "setValue", args: ["2026-11-10"] }],
    });
    expect(result).toMatchObject({ ok: true });
    expect(screen.getByRole("tab", { selected: true }).textContent).toMatch(
      /^Tue/u
    );
    expect(
      screen.getByRole("tabpanel", { name: /^Tue/u }).textContent
    ).toContain("Tuesday, Nov 10");
  });
});
