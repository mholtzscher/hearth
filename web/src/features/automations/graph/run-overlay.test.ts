// @vitest-environment node
import { describe, expect, it } from "vitest";

import { goodnightDocument } from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightBedside,
  goodnightClean,
  goodnightCold,
  goodnightGarage,
  goodnightGarageStopped,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  hallwayFailed,
  hallwayLegacy,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
  porchOffInvoked,
  skipWith,
} from "../../../../.storybook/automation-run-fixtures";
import type { AutomationHistoryEntry } from "../../../api/types";
import { describeAutomationGraph } from "./graph-model";
import { describeRunOnGraph, graphSteps } from "./run-overlay";

/** A Run draws on its own snapshot; a Skip on the definition it matched. */
const overlay = (entry: AutomationHistoryEntry) =>
  describeRunOnGraph(
    describeAutomationGraph(
      entry.kind === "run" ? entry.run.snapshot : goodnightDocument.definition
    ),
    entry
  );
const states = (entry: AutomationHistoryEntry, ids: string[]) => {
  const { nodes } = overlay(entry);
  return Object.fromEntries(ids.map((id) => [id, nodes.get(id)?.state]));
};
const sides = (entry: AutomationHistoryEntry, ids: string[]) => {
  const result = overlay(entry);
  return Object.fromEntries(ids.map((id) => [id, result.sides.get(id)]));
};

describe(describeRunOnGraph, () => {
  it("marks every Step of a clean success done and the path to the end taken", () => {
    const result = overlay(hallwaySucceeded);
    expect(
      Object.fromEntries(
        [
          "#start",
          "#admission",
          "lamp-on",
          "settle",
          "dim",
          "tell",
          "#end",
        ].map((id) => [id, [result.nodes.get(id)?.state, result.into.get(id)]])
      )
    ).toStrictEqual({
      "#start": ["done", "taken"],
      "#admission": ["done", "taken"],
      "lamp-on": ["done", "taken"],
      settle: ["done", "taken"],
      dim: ["done", "taken"],
      tell: ["done", "taken"],
      "#end": ["done", "taken"],
    });
    expect(result.admissionResults.get("lamp-off")).toMatchObject({
      result: "true",
      selected_value: false,
    });
    expect(
      sides(hallwaySucceeded, ["#admission/pass", "#admission/skip"])
    ).toStrictEqual({
      "#admission/pass": "taken",
      "#admission/skip": "not-taken",
    });
    expect({
      admission: result.admission,
      cause: result.cause,
      matched: result.matchedTriggerIds,
      stoppedAt: result.stoppedAt,
    }).toStrictEqual({
      admission: "passed",
      cause: { kind: "schedule" },
      matched: ["dusk"],
      stoppedAt: undefined,
    });
  });

  it("stops at a failed Command and leaves later Steps not reached", () => {
    const result = overlay(hallwayFailed);
    expect(
      states(hallwayFailed, ["lamp-on", "settle", "dim", "#end"])
    ).toStrictEqual({
      "lamp-on": "failed",
      settle: "not-reached",
      dim: "not-reached",
      "#end": "not-reached",
    });
    expect(result.into.get("settle")).toBe("not-taken");
    expect(result.into.get("#end")).toBe("not-taken");
    expect(result.stoppedAt).toBe("lamp-on");
    expect(result.nodes.get("lamp-on")?.execution).toMatchObject({
      evidence: { reason_code: "entity_unavailable" },
    });
  });

  it("leaves what a running Run has not reached yet unknown", () => {
    const result = overlay(hallwayRunning);
    expect(
      states(hallwayRunning, ["lamp-on", "settle", "dim", "#end"])
    ).toStrictEqual({
      "lamp-on": "done",
      settle: "running",
      dim: "upcoming",
      "#end": "upcoming",
    });
    expect(result.into.get("dim")).toBe("unknown");
    expect(result.runningAt).toBe("settle");
    expect(result.cause).toStrictEqual({ kind: "manual" });
  });

  it("stops an interrupted Run at the Step it was in", () => {
    const result = overlay(goodnightInterrupted);
    expect(result.nodes.get("settle")?.state).toBe("interrupted");
    expect(result.stoppedAt).toBe("settle");
    expect(
      states(goodnightInterrupted, ["windows-open", "goodnight", "#end"])
    ).toStrictEqual({
      "windows-open": "not-reached",
      goodnight: "not-reached",
      "#end": "not-reached",
    });
    expect(result.into.get("windows-open")).toBe("not-taken");
  });

  it("takes a side a Run stopped inside without leaving it for the line below", () => {
    const stopped = overlay(goodnightGarageStopped);
    expect(stopped.sides.get("garage-open/then")).toBe("taken");
    expect(stopped.exits.get("garage-open/then")).toBe("not-taken");
    expect(stopped.exits.get("garage-open/else")).toBe("not-taken");
    const finished = overlay(goodnightGarage);
    expect(finished.exits.get("garage-open/then")).toBe("taken");
    expect(finished.exits.get("garage-still-open/then")).toBe("taken");
  });

  it("follows an If to its then side", () => {
    expect(
      sides(porchDark, [
        "dark/then",
        "dark/else",
        "locked-up/then",
        "locked-up/else",
      ])
    ).toStrictEqual({
      "dark/then": "taken",
      "dark/else": "not-taken",
      "locked-up/then": "not-taken",
      "locked-up/else": "not-taken",
    });
    expect(
      states(porchDark, [
        "porch-on",
        "hold",
        "porch-off",
        "locked-up",
        "motion-alert",
      ])
    ).toStrictEqual({
      "porch-on": "done",
      hold: "done",
      "porch-off": "done",
      "locked-up": "not-reached",
      "motion-alert": "not-reached",
    });
  });

  it("follows an If to its else side and a nested If inside it", () => {
    expect(
      sides(porchLight, [
        "dark/then",
        "dark/else",
        "locked-up/then",
        "locked-up/else",
      ])
    ).toStrictEqual({
      "dark/then": "not-taken",
      "dark/else": "taken",
      "locked-up/then": "taken",
      "locked-up/else": "not-taken",
    });
    expect(
      states(porchLight, ["porch-on", "locked-up", "motion-alert", "#end"])
    ).toStrictEqual({
      "porch-on": "not-reached",
      "locked-up": "done",
      "motion-alert": "done",
      "#end": "done",
    });
  });

  it("takes the empty else side of an If without else when it was false", () => {
    expect(
      sides(goodnightClean, ["lock-check/then", "lock-check/else"])
    ).toStrictEqual({
      "lock-check/then": "not-taken",
      "lock-check/else": "taken",
    });
    expect(overlay(goodnightClean).nodes.get("lock-failed")?.state).toBe(
      "not-reached"
    );
  });

  it("follows a Choose to its selected branch and to its default", () => {
    const branches = [
      "heating/branch/freezing",
      "heating/branch/cold",
      "heating/default",
    ];
    expect(sides(goodnightCold, branches)).toStrictEqual({
      "heating/branch/freezing": "not-taken",
      "heating/branch/cold": "taken",
      "heating/default": "not-taken",
    });
    expect(
      states(goodnightCold, ["heat-high", "heat-mid", "heat-low"])
    ).toStrictEqual({
      "heat-high": "not-reached",
      "heat-mid": "done",
      "heat-low": "not-reached",
    });
    expect(sides(goodnightClean, branches)).toStrictEqual({
      "heating/branch/freezing": "not-taken",
      "heating/branch/cold": "not-taken",
      "heating/default": "taken",
    });
  });

  it("follows nested forks three levels into a taken side", () => {
    expect(
      sides(goodnightGarage, [
        "garage-open/then",
        "garage-still-open/then",
        "garage-still-open/else",
      ])
    ).toStrictEqual({
      "garage-open/then": "taken",
      "garage-still-open/then": "taken",
      "garage-still-open/else": "not-taken",
    });
    expect(
      states(goodnightGarage, ["close-garage", "garage-wait", "garage-alert"])
    ).toStrictEqual({
      "close-garage": "done",
      "garage-wait": "done",
      "garage-alert": "done",
    });
    // Sides of a check that was never reached are not taken, all the way down.
    expect(
      sides(goodnightClean, [
        "rain-expected/then",
        "heavy-rain/then",
        "heavy-rain/else",
      ])
    ).toStrictEqual({
      "rain-expected/then": "not-taken",
      "heavy-rain/then": "not-taken",
      "heavy-rain/else": "not-taken",
    });
  });

  it("ends a Skip whose admission check said no at that check", () => {
    for (const entry of [hallwaySkipped, skipWith("conditions_false")]) {
      const result =
        entry === hallwaySkipped
          ? describeRunOnGraph(
              describeAutomationGraph(
                (
                  hallwaySucceeded as Extract<
                    AutomationHistoryEntry,
                    { kind: "run" }
                  >
                ).run.snapshot
              ),
              entry
            )
          : overlay(entry);
      expect({
        admission: result.nodes.get("#admission")?.state,
        start: result.nodes.get("#start")?.state,
        skip: result.sides.get("#admission/skip"),
        pass: result.sides.get("#admission/pass"),
        stoppedAt: result.stoppedAt,
        outcome: result.admission,
      }).toStrictEqual({
        admission: "skipped",
        start: "done",
        skip: "taken",
        pass: "not-taken",
        stoppedAt: "#admission",
        outcome: "not-passed",
      });
    }
    const unknown = overlay(skipWith("conditions_unknown"));
    expect(unknown.admission).toBe("unknown");
    expect(unknown.admissionResults.get("someone-home")).toMatchObject({
      unknown_reason: "state_missing",
    });
    expect(unknown.nodes.get("#admission")?.state).toBe("skipped");
  });

  it("ends a busy or stale Skip at the start, before the admission check", () => {
    for (const reason of ["automation_busy", "stale_fact"] as const) {
      const result = overlay(skipWith(reason));
      expect({
        reason: result.skipReason,
        start: result.nodes.get("#start")?.state,
        admission: result.nodes.get("#admission")?.state,
        into: result.into.get("#admission"),
        skip: result.sides.get("#admission/skip"),
        outcome: result.admission,
        stoppedAt: result.stoppedAt,
        matched: result.matchedTriggerIds,
        lock: result.nodes.get("lock")?.state,
      }).toStrictEqual({
        reason,
        start: "skipped",
        admission: "not-reached",
        into: "not-taken",
        skip: "not-taken",
        outcome: "not-evaluated",
        stoppedAt: "#start",
        matched: ["bedside"],
        lock: "not-reached",
      });
    }
  });

  it("passes a manual Run with bypassed Conditions through the admission check", () => {
    const result = overlay(goodnightManual);
    expect(result.admission).toBe("bypassed");
    expect(result.admissionResults.size).toBe(0);
    expect(result.cause).toStrictEqual({ kind: "manual" });
    expect(result.matchedTriggerIds).toStrictEqual([]);
    expect(result.sides.get("#admission/pass")).toBe("taken");
  });

  it("records what started a Run: a Device Fact's Trigger or a parent Automation", () => {
    expect(overlay(goodnightBedside).matchedTriggerIds).toStrictEqual([
      "bedside",
    ]);
    expect(overlay(goodnightBedside).cause).toMatchObject({
      kind: "device_fact",
      fact: { family: "entity_event", name: "single_press" },
    });
    const child = overlay(porchOffInvoked);
    expect(child.cause).toMatchObject({
      kind: "invocation",
      parent_step_id: "porch-routine",
    });
    expect(child.admission).toBe("not-configured");
    expect(child.nodes.get("off")?.state).toBe("done");
  });

  it("draws a legacy Run's path from its trace although value evidence is unavailable", () => {
    const result = overlay(hallwayLegacy);
    expect(result.nodes.get("dim")?.state).toBe("done");
    expect(result.nodes.get("dim")?.execution?.evidence).not.toHaveProperty(
      "inputs"
    );
    expect(result.into.get("#end")).toBe("taken");
  });

  it("counts every Step of the definition", () => {
    expect(
      graphSteps(describeAutomationGraph(goodnightDocument.definition))
    ).toHaveLength(30);
    expect(overlay(goodnightLockFailed).stoppedAt).toBe("lock");
  });
});
