// @vitest-environment node
import { describe, expect, it } from "vitest";

import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightLockFailed,
  hallwayFailed,
  hallwaySkipped,
  hallwaySucceeded,
  porchLight,
} from "../../../../.storybook/automation-run-fixtures";
import type {
  AutomationDefinition,
  AutomationHistoryEntry,
} from "../../../api/types";
import { describeFlow } from "./flow-model";
import { describeFlowRun } from "./flow-run";
import type { FlowRunWording } from "./flow-run";

const refs: FlowRunWording["refs"] = {
  entity: () => {},
  destinationName: () => "Household",
  entityLabel: () => {},
  childName: () => {},
  childMissing: () => false,
} as unknown as FlowRunWording["refs"];

const draw = (
  definition: AutomationDefinition,
  entry: AutomationHistoryEntry
) => {
  const snapshot = entry.kind === "run" ? entry.run.snapshot : definition;
  const model = describeFlow(snapshot);
  return {
    model,
    run: describeFlowRun(model, snapshot, entry, {
      refs,
      now: new Date("2026-11-09T12:00:00Z"),
      zone: "America/New_York",
    }),
  };
};

const pathInto = (
  run: ReturnType<typeof draw>["run"],
  source: string,
  target: string
) => run.edges.get(`${source}->${target}`);

describe("Runs on the flow", () => {
  it("marks every Step done and every line taken for a Run that finished", () => {
    const { run } = draw(hallwayDocument.definition, hallwaySucceeded);
    expect(run.nodes.get("lamp-on")?.state).toBe("done");
    expect(run.nodes.get("lamp-on")?.line).toBeUndefined();
    expect(pathInto(run, "lamp-on", "settle")).toBe("taken");
    expect(pathInto(run, "#admission", "#skip")).toBe("not-taken");
    expect(run.stuck).toBeUndefined();
  });

  it("stops the path at a failed Step and names where to jump", () => {
    const { run } = draw(hallwayDocument.definition, hallwayFailed);
    expect(run.nodes.get("lamp-on")?.state).toBe("failed");
    expect(run.nodes.get("lamp-on")?.line?.text).toBe(
      "Failed: the device was unavailable"
    );
    expect(run.nodes.get("settle")?.state).toBe("not-reached");
    expect(pathInto(run, "lamp-on", "settle")).toBe("not-taken");
    expect(run.stuck).toStrictEqual({
      id: "lamp-on",
      label: "Jump to where it stopped",
    });
  });

  it("sends a Skip down the Only if's dead end", () => {
    const { run } = draw(hallwayDocument.definition, hallwaySkipped);
    expect(pathInto(run, "#admission", "#skip")).toBe("taken");
    expect(run.nodes.get("#skip")?.state).toBe("skipped");
    expect(run.nodes.get("lamp-on")?.state).toBe("not-reached");
  });

  it("follows a check's No side and back to the line below", () => {
    const { run, model } = draw(porchDocument.definition, porchLight);
    expect(pathInto(run, "dark", "locked-up")).toBe("taken");
    expect(pathInto(run, "dark", "porch-on")).toBe("not-taken");
    const back = model.edges.find(
      (edge) => edge.source === "dark/join" && edge.target === "#end"
    );
    expect(back && run.edges.get(back.id)).toBe("taken");
  });

  it("counts the Steps of the definition the Run ran on in its summary", () => {
    const { run } = draw(goodnightDocument.definition, goodnightLockFailed);
    expect(run.summary).toMatch(/2 of 30 steps ran\.$/u);
  });
});
