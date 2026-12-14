import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it } from "vitest";

import { hallwayDocument } from "../../../../.storybook/automation-graph-fixtures";
import { zonedExact } from "../../../lib/zoned-time";
import { RunDetails } from "./run-details";

const refs = {
  document: hallwayDocument,
  entityLabel: (id: string) => id,
  destinationName: (id: string) => id,
  childName: (id: string) => id,
  childMissing: () => false,
};

describe(RunDetails, () => {
  afterEach(cleanup);

  it("discloses codes and exact parameters together", async () => {
    const agent = createAgent();
    const parameters = '{"level":9007199254740993}';
    render(
      <RunDetails
        refs={refs}
        zone="UTC"
        words={{
          tone: "error",
          outcome: "Failed",
          evidence: ["The device rejected it"],
          code: "upstream_rejected",
        }}
        exact={<code>{parameters}</code>}
      />
    );
    expect(screen.queryByText(/upstream_rejected/u)).toBeNull();
    expect(screen.queryByText(parameters)).toBeNull();
    const result = await agent.act({
      steps: [{ ref: "Technical details", action: "setOpen", args: [true] }],
    });
    expect(result.ok).toBeTruthy();
    await expect(screen.findByText(/upstream_rejected/u)).resolves.toBeTruthy();
    expect(screen.getByText(parameters)).toBeTruthy();
  });

  it("shows household time and sub-second elapsed time beside the evidence", () => {
    const started = "2026-11-09T03:30:00.920Z";
    const zone = "America/New_York";
    render(
      <RunDetails
        refs={refs}
        zone={zone}
        words={{
          tone: "error",
          outcome: "Failed",
          evidence: ["The device rejected it"],
        }}
        times={{ started, completed: "2026-11-09T03:30:01.040Z" }}
      />
    );
    expect(screen.getByText("The device rejected it")).toBeTruthy();
    expect(
      screen.getByText(zonedExact(started, zone)).getAttribute("datetime")
    ).toBe(started);
    expect(screen.getByText("120 ms")).toBeTruthy();
  });

  it("shows the recorded end separately from a Wait's actual elapsed time", () => {
    render(
      <RunDetails
        refs={refs}
        zone="UTC"
        words={{ tone: "ok", outcome: "Wait ended at 10:40:02 PM" }}
        times={{
          started: "2026-11-09T22:30:02Z",
          completed: "2026-11-09T22:40:02.001Z",
          spanLabel: "Elapsed",
        }}
      />
    );
    expect(screen.getByText("Wait ended at 10:40:02 PM")).toBeTruthy();
    expect(screen.getByText("Elapsed 10 min 1 ms")).toBeTruthy();
  });

  it("omits the disclosure when only a recorded outcome and elapsed time are available", () => {
    render(
      <RunDetails
        refs={refs}
        zone="UTC"
        words={{ tone: "warn", outcome: "Command sent · unconfirmed" }}
        times={{
          started: "2026-11-09T03:30:00Z",
          completed: "2026-11-09T03:30:02Z",
        }}
      />
    );
    expect(screen.getByText("2 s")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
