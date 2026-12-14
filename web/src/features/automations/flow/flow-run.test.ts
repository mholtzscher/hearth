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
  hallwayManual,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchLight,
  Trace,
} from "../../../../.storybook/automation-run-fixtures";
import type {
  AutomationAdmissionCause,
  AutomationDefinition,
  AutomationHistoryEntry,
} from "../../../api/types";
import { describeFlow } from "./flow-model";
import { describeFlowRun, runBorderTone } from "./flow-run";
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
    run: describeFlowRun(model, entry, {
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

const schedules: AutomationDefinition = {
  ...hallwayDocument.definition,
  triggers: [
    { id: "morning", kind: "cron", expression: "0 7 * * *" },
    ...hallwayDocument.definition.triggers,
    { id: "evening", kind: "cron", expression: "30 17 * * *" },
  ],
};

const scheduledFlow = (
  cause: AutomationAdmissionCause,
  ids: string[],
  snapshot = schedules
) => {
  if (hallwaySucceeded.kind !== "run") {
    throw new Error("Expected the hallway Run");
  }
  return draw(snapshot, {
    kind: "run",
    run: {
      ...hallwaySucceeded.run,
      snapshot,
      cause,
      matched_trigger_ids: ids,
    },
  }).run;
};

const invocation: AutomationAdmissionCause = {
  kind: "invocation",
  parent_automation_id: "parent",
  parent_run_id: "run",
  parent_step_id: "step",
};

const morning = "#start/trigger/morning";
const dusk = "#start/trigger/dusk";
const evening = "#start/trigger/evening";
const join = "#start/join";
const noTriggers = { ...hallwayDocument.definition, triggers: [] };

const manualSkip = (definition: AutomationDefinition, busy = false) => {
  if (hallwaySkipped.kind !== "skip" || !definition.conditions) {
    throw new Error("Expected the hallway Skip with conditions");
  }
  return draw(definition, {
    kind: "skip",
    skip: {
      ...hallwaySkipped.skip,
      cause: { kind: "manual" },
      matched_triggers: [],
      reason: busy ? "automation_busy" : "conditions_false",
      condition_decision: busy
        ? {
            mode: "not_evaluated",
            bypass_requested: false,
            snapshot: definition.conditions,
          }
        : hallwaySkipped.skip.condition_decision,
    },
  }).run;
};

describe("Runs on the flow", () => {
  it("marks every Step done and every line taken for a Run that finished", () => {
    const { run } = draw(hallwayDocument.definition, hallwaySucceeded);
    expect(run.nodes.get("lamp-on")?.state).toBe("done");
    expect(run.nodes.get("lamp-on")?.line?.text).toBe(
      "Matching state reported"
    );
    expect(pathInto(run, "lamp-on", "settle")).toBe("taken");
    expect(pathInto(run, "#admission", "#skip")).toBe("not-taken");
    expect(run.stuck).toBeUndefined();
  });

  it("takes every matched schedule by id, even among identical kinds", () => {
    const run = scheduledFlow({ kind: "schedule" }, ["evening", "dusk"]);
    for (const id of [dusk, evening]) {
      expect(run.nodes.get(id)).toMatchObject({
        state: "done",
        line: { text: "Matched" },
        details: { words: { evidence: ["Started by its schedule"] } },
      });
      expect(pathInto(run, id, join)).toBe("taken");
    }
    expect(run.nodes.get(morning)).toStrictEqual({
      state: "not-reached",
      outcome: "not reached",
    });
    expect(pathInto(run, morning, join)).toBe("not-taken");
    expect(pathInto(run, join, "#admission")).toBe("taken");
  });

  it("shows only retained Skip matches without claiming a Run started", () => {
    const { run } = draw(schedules, hallwaySkipped);
    expect(run.nodes.get(dusk)?.line?.text).toBe("Matched");
    expect(run.nodes.get(dusk)?.details?.words.outcome).toBe("Matched");
    expect(run.nodes.get(dusk)?.details?.words.evidence).not.toContain(
      "Started by its schedule"
    );
  });

  it("routes a Skip from the matched schedule through admission", () => {
    const { run } = draw(schedules, hallwaySkipped);
    expect(pathInto(run, dusk, join)).toBe("taken");
    expect(pathInto(run, evening, join)).toBe("not-taken");
    expect(pathInto(run, join, "#admission")).toBe("taken");
    expect(pathInto(run, "#admission", "#skip")).toBe("taken");
  });

  it("stops a busy Skip at the matched schedule before the join", () => {
    if (hallwaySkipped.kind !== "skip" || !schedules.conditions) {
      throw new Error("Expected the hallway Skip with conditions");
    }
    const { run } = draw(schedules, {
      kind: "skip",
      skip: {
        ...hallwaySkipped.skip,
        reason: "automation_busy",
        condition_decision: {
          mode: "not_evaluated",
          bypass_requested: false,
          snapshot: schedules.conditions,
        },
      },
    });
    expect(run.nodes.get(dusk)).toMatchObject({
      state: "skipped",
      line: { text: "Didn't start: it was already running" },
    });
    expect(run.nodes.get(evening)?.line).toBeUndefined();
    expect(pathInto(run, dusk, join)).toBe("not-taken");
    expect(pathInto(run, join, "#admission")).toBe("not-taken");
  });

  it("shows the recorded Wait end without repeating the configured duration", () => {
    const { run } = draw(hallwayDocument.definition, hallwaySucceeded);
    const wait = run.nodes.get("settle");
    expect(wait?.line?.text).toMatch(/^Wait ended at (?:5|17):40:04/u);
    expect(wait?.details?.words.outcome).toBe(wait?.line?.text);
    expect(wait?.details?.times).toStrictEqual({
      started: expect.any(String),
      showStartLabel: true,
    });
  });

  it("keeps actual elapsed time separate when a Wait runs long", () => {
    if (hallwaySucceeded.kind !== "run") {
      throw new Error("Expected the hallway Run");
    }
    const { run } = draw(hallwayDocument.definition, {
      kind: "run",
      run: {
        ...hallwaySucceeded.run,
        executions: hallwaySucceeded.run.executions.map((execution) =>
          execution.kind === "delay" && execution.phase === "succeeded"
            ? { ...execution, completed_at: "2026-11-08T22:40:04.001Z" }
            : execution
        ),
      },
    });
    const wait = run.nodes.get("settle");
    expect(wait?.details?.times).toStrictEqual({
      started: "2026-11-08T22:30:04Z",
      showStartLabel: true,
      completed: "2026-11-08T22:40:04.001Z",
      spanLabel: "Elapsed",
    });
    expect(wait?.details?.words.outcome).toBe(wait?.line?.text);
  });

  it("names a manual Run only in the summary when bypassing a schedule", () => {
    const { run } = draw(hallwayDocument.definition, hallwayManual);
    expect(run.nodes.get("#start")).toStrictEqual({
      state: "not-reached",
      outcome: "not reached",
    });
    expect(pathInto(run, "#start", "#admission")).toBe("not-taken");
    expect(run.nodes.get("#admission")?.state).toBe("done");
    expect(run.summary).toMatch(/^Started by hand · /u);
  });

  it("shows a triggerless manual start once, on the Start card", () => {
    const run = scheduledFlow({ kind: "manual" }, [], noTriggers);
    expect(run.nodes.get("#start")?.line?.text).toBe("Started by hand");
    expect(runBorderTone(run.nodes.get("#start"))).toBe("neutral");
    expect(run.summary).not.toContain("Started by hand");
  });

  it("shows a triggerless manual Skip as a request on the Start card", () => {
    const run = manualSkip(noTriggers);
    expect(run.nodes.get("#start")).toMatchObject({
      line: { text: "Requested by hand" },
      details: { words: { outcome: "Requested by hand" } },
    });
    expect(run.nodes.get("#start")?.details?.words.evidence).toBeUndefined();
    expect(run.summary).not.toMatch(/Requested|Started|Matched/u);
    expect(run.summary).toContain("Didn't run: the Only if check said no");
  });

  it.each([
    { definition: hallwayDocument.definition, starts: ["#start"] },
    { definition: schedules, starts: [morning, dusk, evening] },
  ])("manual Skip bypasses $starts", ({ definition, starts }) => {
    const run = manualSkip(definition);
    expect(run.summary).toMatch(/^Requested by hand · /u);
    expect(run.summary).not.toMatch(/Started|Matched/u);
    for (const id of starts) {
      expect(run.nodes.get(id)).toStrictEqual({
        state: "not-reached",
        outcome: "not reached",
      });
    }
    expect(pathInto(run, "#admission", "#skip")).toBe("taken");
  });

  it("keeps the busy warning and names the manual request once", () => {
    const run = manualSkip(noTriggers, true);
    expect(run.summary).toMatch(/^Requested by hand · /u);
    expect(run.nodes.get("#start")).toMatchObject({
      state: "skipped",
      line: { text: "Didn't start: it was already running" },
      details: { words: { code: "automation_busy" } },
    });
  });

  it("names the invocation in the summary for one bypassed schedule", () => {
    const run = scheduledFlow(invocation, [], hallwayDocument.definition);
    expect(run.nodes.get("#start")?.line).toBeUndefined();
    expect(run.summary).toMatch(/^Started by another Automation · /u);
  });

  it.each([
    { cause: { kind: "manual" }, text: "Started by hand" },
    { cause: invocation, text: "Started by another Automation" },
  ] as const)(
    "reports $text without selecting a schedule",
    ({ cause, text }) => {
      const run = scheduledFlow(cause, []);
      expect(run.summary).toContain(text);
      for (const id of [morning, dusk, evening]) {
        expect(run.nodes.get(id)).toStrictEqual({
          state: "not-reached",
          outcome: "not reached",
        });
        expect(pathInto(run, id, join)).toBe("not-taken");
      }
      expect(pathInto(run, join, "#admission")).toBe("taken");
    }
  );

  it("marks the failed Action without coloring the unreached Wait", () => {
    const { run } = draw(hallwayDocument.definition, hallwayFailed);
    expect(runBorderTone(run.nodes.get("lamp-on"))).toBe("error");
    expect(runBorderTone(run.nodes.get("settle"))).toBeUndefined();
  });

  it.each(["May have been sent", "Result unknown"])(
    "keeps the warning border for a failed Step with uncertain evidence: %s",
    (text) => {
      expect(
        runBorderTone({
          state: "failed",
          outcome: "failed",
          line: { tone: "warn", text },
        })
      ).toBe("warn");
    }
  );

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

  it("keeps delivery uncertainty visible on a successful Run", () => {
    const { run } = draw(hallwayDocument.definition, hallwaySucceeded);
    expect(runBorderTone(run.nodes.get("lamp-on"))).toBe("ok");
    expect(runBorderTone(run.nodes.get("tell"))).toBe("warn");
  });

  it("distinguishes a running Wait from the upcoming Action", () => {
    const { run } = draw(hallwayDocument.definition, hallwayRunning);
    expect(runBorderTone(run.nodes.get("settle"))).toBe("info");
    expect(run.nodes.get("dim")?.state).toBe("upcoming");
    expect(runBorderTone(run.nodes.get("dim"))).toBeUndefined();
  });

  it("names the running Step in the summary", () => {
    const { run } = draw(hallwayDocument.definition, hallwayRunning);
    expect(run.summary).toContain("Running: “Wait 10 minutes”.");
  });

  it("measures an ongoing wait from the Step start, not the Run start", () => {
    const { run } = draw(hallwayDocument.definition, hallwayRunning);
    expect(run.nodes.get("settle")?.details?.times).toStrictEqual({
      started: "2026-11-09T09:56:04Z",
      elapsedMs: 7_436_000,
    });
    expect(run.nodes.get("lamp-on")?.details?.times).toStrictEqual({
      started: "2026-11-09T09:56:01Z",
      completed: "2026-11-09T09:56:03Z",
    });
  });

  it("does not keep counting an unfinished execution after interruption", () => {
    if (hallwayRunning.kind !== "run") {
      throw new Error("Expected the hallway Run");
    }
    const { run } = draw(hallwayDocument.definition, {
      kind: "run",
      run: {
        ...hallwayRunning.run,
        status: "interrupted",
        failure_code: "core_restarted",
        completed_at: "2026-11-09T09:57:00Z",
      },
    });
    expect(run.nodes.get("settle")?.details?.times).toStrictEqual({
      started: "2026-11-09T09:56:04Z",
    });
  });

  it("keeps the failed Step id when the snapshot has no matching Step", () => {
    if (hallwayFailed.kind !== "run") {
      throw new Error("Expected the hallway Run");
    }
    const { run } = draw(hallwayDocument.definition, {
      kind: "run",
      run: {
        ...hallwayFailed.run,
        executions: hallwayFailed.run.executions.map((execution) => ({
          ...execution,
          step_id: "unknown-step",
        })),
      },
    });
    expect(run.summary).toContain("Failed at “unknown-step”.");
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

  it("locates the exact matched condition inside a nested Choose", () => {
    const [dark] = porchDocument.definition.steps;
    const heating = goodnightDocument.definition.steps.find(
      (step) => step.id === "heating"
    );
    if (
      porchLight.kind !== "run" ||
      dark.kind !== "if" ||
      heating?.kind !== "choose"
    ) {
      throw new Error("Expected the porch check and heating choices");
    }
    const snapshot = {
      ...porchDocument.definition,
      steps: [{ ...dark, else: [heating] }],
    };
    const trace = new Trace(porchLight.run.started_at)
      .ifStep("dark", "else", [{ id: "dim-outside", entity: 703, value: 40 }])
      .choose("heating", "cold", [
        {
          branch: "freezing",
          leaf: { id: "below-zero", entity: 101, value: 3000 },
        },
        {
          branch: "cold",
          leaf: { id: "below-eight", entity: 101, value: 3000 },
        },
      ])
      .command("heat-mid", { low: 18_000, high: 24_000 });
    const { run } = draw(snapshot, {
      kind: "run",
      run: { ...porchLight.run, snapshot, executions: trace.executions },
    });
    const evidence = run.nodes.get("heating")?.details?.words.evidence;
    expect(evidence?.[0]).toStrictEqual({
      exactCondition: heating.branches[1].conditions,
      path: ["steps", 0, "else", 0, "branches", 1, "conditions"],
    });
  });

  it("counts the Steps of the definition the Run ran on in its summary", () => {
    const { run } = draw(goodnightDocument.definition, goodnightLockFailed);
    expect(run.summary).toMatch(/2 of 30 steps ran\.$/u);
  });
});
