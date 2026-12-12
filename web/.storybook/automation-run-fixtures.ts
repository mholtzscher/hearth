import type {
  AutomationAdmissionCause,
  AutomationCondition,
  AutomationConditionDecision,
  AutomationConditionNodeResult,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationRun,
  AutomationStepExecution,
} from "../src/api/types";
import { readAutomationDocument } from "../src/features/automations/document";
import type { AutomationDocument } from "../src/features/automations/document";
import { automationId } from "./automation-fixtures";
import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
  porchOffAutomationId,
} from "./automation-graph-fixtures";
import { entityId, observedAt } from "./fixtures";

/**
 * Synthetic retained history for the graph stories, shaped exactly like Core's
 * Run and Skip detail. Times sit before the preview's fixed clock
 * (2026-11-09T10:00:30Z) and fall on household wall-clock times in the
 * fixture household's zone (America/New_York, UTC-5 after Nov 1), so a 10:30 PM
 * schedule's Runs read 10:30 PM; they do not establish real device effects.
 */

export const id = (prefix: string, n: number) =>
  `${prefix}_01930000-0000-7000-8000-${String(n).padStart(12, "0")}`;
const goodnightId = id("aut", 21);
const hallwayId = automationId;
const porchId = id("aut", 22);

/** Seconds after a start time, as an RFC 3339 instant. */
const at = (start: string, seconds: number) =>
  new Date(Date.parse(start) + seconds * 1000)
    .toISOString()
    .replace(".000Z", "Z");

type Execution = AutomationStepExecution;
interface Leaf {
  id: string;
  entity: number;
  value: unknown;
  result: "true" | "false";
  observedAt: string;
}
const stateNode = (leaf: Leaf): AutomationConditionNodeResult => ({
  id: leaf.id,
  kind: "entity_state",
  result: leaf.result,
  selected_value: leaf.value,
  observation_id: id("obs", leaf.entity),
  observed_at: leaf.observedAt,
});
const evaluation = (
  evaluatedAt: string,
  result: "true" | "false",
  leaves: Leaf[]
) => ({
  evaluated_at: evaluatedAt,
  result,
  nodes: leaves.map(stateNode),
});

type ChooseEvaluations = {
  branch_id: string;
  evaluation: ReturnType<typeof evaluation>;
}[];
const chooseEvidence = (selected: string, evaluations: ChooseEvaluations) => {
  if (selected === "default") {
    return { outcome: "default" as const, evaluations };
  }
  if (selected === "none") {
    return { outcome: "no_match" as const, evaluations };
  }
  return {
    outcome: "branch" as const,
    selected_branch_id: selected,
    evaluations,
  };
};

/** One run of Steps, each starting a second after the previous one finished. */
export class Trace {
  private readonly rows: Execution[] = [];
  private clock: number;
  constructor(start: string) {
    this.clock = Date.parse(start);
  }
  private time(seconds = 1) {
    this.clock += seconds * 1000;
    return new Date(this.clock).toISOString().replace(".000Z", "Z");
  }
  private add(
    row: Omit<Execution, "sequence" | "started_at"> & {
      started_at?: string;
    }
  ) {
    this.rows.push({
      sequence: this.rows.length,
      started_at: row.started_at ?? this.time(),
      ...row,
    } as Execution);
    return this;
  }
  command(
    stepId: string,
    parameters: Record<string, unknown>,
    outcome: "satisfied" | "dispatched" | { failed: string } = "satisfied"
  ) {
    const started = this.time();
    const n = this.rows.length + 100;
    const reservation = {
      command_id: id("cmd", n),
      correlation_id: id("cor", n),
      inputs: { parameters },
    };
    if (typeof outcome === "object") {
      return this.add({
        step_id: stepId,
        kind: "command",
        phase: "failed",
        started_at: started,
        completed_at: this.time(5),
        evidence: {
          ...reservation,
          verified_command_id: id("cmd", n),
          reason_code: outcome.failed,
        },
      });
    }
    return this.add({
      step_id: stepId,
      kind: "command",
      phase: "succeeded",
      started_at: started,
      completed_at: this.time(2),
      evidence: {
        ...reservation,
        verified_command_id: id("cmd", n),
        command_outcome: outcome,
      },
    });
  }
  delay(
    stepId: string,
    seconds: number,
    end: "succeeded" | "running" | { interrupted: string } = "succeeded"
  ) {
    const started = this.time();
    if (end === "running") {
      return this.add({
        step_id: stepId,
        kind: "delay",
        phase: "running",
        started_at: started,
        evidence: {},
      });
    }
    if (typeof end === "object") {
      return this.add({
        step_id: stepId,
        kind: "delay",
        phase: "interrupted",
        started_at: started,
        completed_at: this.time(seconds / 2),
        evidence: { reason_code: end.interrupted },
      });
    }
    return this.add({
      step_id: stepId,
      kind: "delay",
      phase: "succeeded",
      started_at: started,
      completed_at: this.time(seconds),
      evidence: {},
    });
  }
  notify(stepId: string, title: string, message: string) {
    const started = this.time();
    return this.add({
      step_id: stepId,
      kind: "notification",
      phase: "succeeded",
      started_at: started,
      completed_at: this.time(1),
      evidence: {
        attempt_id: id("nat", this.rows.length + 200),
        outcome: "accepted",
        inputs: { title, message },
      },
    });
  }
  ifStep(
    stepId: string,
    outcome: "then" | "else" | "no_match",
    leaves: Omit<Leaf, "observedAt" | "result">[]
  ) {
    const time = this.time();
    const result = outcome === "then" ? "true" : "false";
    return this.add({
      step_id: stepId,
      kind: "if",
      phase: "succeeded",
      started_at: time,
      completed_at: time,
      evidence: {
        outcome,
        evaluations: [
          {
            evaluation: evaluation(
              time,
              result,
              leaves.map((leaf) => ({
                ...leaf,
                result,
                observedAt: at(time, -40),
              }))
            ),
          },
        ],
      },
    });
  }
  choose(
    stepId: string,
    /** A branch id, "default", or "none" when nothing matched and there is no Default. */
    selected: string,
    evaluated: { branch: string; leaf: Omit<Leaf, "observedAt" | "result"> }[]
  ) {
    const time = this.time();
    const evaluations = evaluated.map(({ branch, leaf }) => {
      const result = branch === selected ? "true" : "false";
      return {
        branch_id: branch,
        evaluation: evaluation(time, result, [
          { ...leaf, result, observedAt: at(time, -60) },
        ]),
      };
    });
    return this.add({
      step_id: stepId,
      kind: "choose",
      phase: "succeeded",
      started_at: time,
      completed_at: time,
      evidence: chooseEvidence(selected, evaluations),
    });
  }
  variables(stepId: string, values: Record<string, unknown>) {
    const time = this.time();
    return this.add({
      step_id: stepId,
      kind: "set_variables",
      phase: "succeeded",
      started_at: time,
      completed_at: time,
      evidence: { values },
    });
  }
  read(stepId: string, entity: number, output: unknown) {
    const time = this.time();
    return this.add({
      step_id: stepId,
      kind: "read_state",
      phase: "succeeded",
      started_at: time,
      completed_at: time,
      evidence: {
        read_at: time,
        output,
        observation: {
          observation_id: id("obs", entity + 1000),
          observed_at: at(time, -90),
        },
      },
    });
  }
  subAutomation(stepId: string, childRun: string) {
    const started = this.time();
    return this.add({
      step_id: stepId,
      kind: "sub_automation",
      phase: "succeeded",
      started_at: started,
      completed_at: this.time(3),
      evidence: { child_run_id: childRun },
    });
  }
  get executions(): Execution[] {
    return this.rows;
  }
  get now(): string {
    return new Date(this.clock).toISOString().replace(".000Z", "Z");
  }
}

const admission = (
  condition: AutomationCondition | undefined,
  evaluatedAt: string,
  result: "true" | "false",
  leaves: Omit<Leaf, "observedAt" | "result">[],
  observed = at(evaluatedAt, -120)
): AutomationConditionDecision =>
  condition
    ? {
        mode: "evaluated",
        bypass_requested: false,
        snapshot: condition,
        evaluation: evaluation(
          evaluatedAt,
          result,
          leaves.map((leaf) => ({
            ...leaf,
            result,
            observedAt: observed,
          }))
        ),
      }
    : { mode: "not_configured", bypass_requested: false };

const schedule: AutomationAdmissionCause = { kind: "schedule" };

export const runEntry = (
  automation: { id: string; snapshot: AutomationDefinition; revision?: number },
  fields: Pick<
    AutomationRun,
    | "id"
    | "cause"
    | "matched_trigger_ids"
    | "started_at"
    | "executions"
    | "condition_decision"
  > &
    (
      | { status: "running" }
      | { status: "succeeded"; completed_at: string }
      | {
          status: "failed" | "interrupted";
          completed_at: string;
          failure_code: string;
        }
    ) & { data_evidence?: AutomationRun["data_evidence"] }
): AutomationHistoryEntry => ({
  kind: "run",
  run: {
    automation_id: automation.id,
    automation_name: automation.snapshot.name,
    revision: automation.revision ?? 3,
    snapshot: automation.snapshot,
    data_evidence: fields.data_evidence ?? "recorded",
    value_initialization:
      fields.data_evidence === "legacy_unavailable"
        ? null
        : { kind: "initialized", recorded_at: fields.started_at, values: {} },
    ...fields,
  } as AutomationRun,
});

// Hallway light at dusk

const hallway = {
  id: hallwayId,
  snapshot: hallwayDocument.definition,
};
const hallwayAdmission = (time: string, lampOn: boolean, observed?: string) =>
  admission(
    hallway.snapshot.conditions,
    time,
    lampOn ? "false" : "true",
    [{ id: "lamp-off", entity: 14, value: lampOn }],
    observed
  );

/** The idle story reads the same lamp observation that admitted its Run. */
export const idleHallwayLamp = {
  value: false,
  observation_id: id("obs", 14),
  observed_at: observedAt,
  adapter_received_at: observedAt,
};

/** Last evening's scheduled Run: every Step confirmed or accepted. */
export const hallwaySucceeded = (() => {
  const start = "2026-11-08T22:30:00Z";
  const trace = new Trace(start)
    .command("lamp-on", { value: true })
    .delay("settle", 600)
    .command("dim", { value: 40 })
    .notify(
      "tell",
      "Hallway light",
      "The hallway light is on for the evening."
    );
  return runEntry(hallway, {
    id: id("arn", 1),
    cause: schedule,
    matched_trigger_ids: ["dusk"],
    started_at: start,
    condition_decision: hallwayAdmission(start, false),
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
})();

/** The lamp was already on, so the admission check said no and no Run started. */
export const hallwaySkipped: AutomationHistoryEntry = {
  kind: "skip",
  skip: {
    id: id("ask", 2),
    automation_id: hallwayId,
    automation_name: hallway.snapshot.name,
    revision: 3,
    cause: schedule,
    condition_decision: hallwayAdmission("2026-11-07T22:30:00Z", true),
    matched_triggers: hallway.snapshot.triggers,
    reason: "conditions_false",
    skipped_at: "2026-11-07T22:30:00Z",
  },
};

/** The first Command failed: the lamp was unavailable, so nothing confirmed it. */
export const hallwayFailed = (() => {
  const start = "2026-11-06T22:30:00Z";
  const trace = new Trace(start).command(
    "lamp-on",
    { value: true },
    { failed: "entity_unavailable" }
  );
  return runEntry(hallway, {
    id: id("arn", 3),
    cause: schedule,
    matched_trigger_ids: ["dusk"],
    started_at: start,
    condition_decision: hallwayAdmission(start, false),
    executions: trace.executions,
    status: "failed",
    completed_at: trace.now,
    failure_code: "entity_unavailable",
  });
})();

/** Started by hand a few minutes ago and still inside its ten-minute wait. */
export const hallwayRunning = (() => {
  const start = "2026-11-09T09:56:00Z";
  const trace = new Trace(start)
    .command("lamp-on", { value: true })
    .delay("settle", 600, "running");
  return runEntry(hallway, {
    id: id("arn", 4),
    cause: { kind: "manual" },
    matched_trigger_ids: [],
    started_at: start,
    condition_decision: hallwayAdmission(start, false),
    executions: trace.executions,
    status: "running",
  });
})();

/** Started by hand yesterday morning; the admission check still ran. */
export const hallwayManual = (() => {
  const start = "2026-11-08T13:15:00Z";
  const trace = new Trace(start)
    .command("lamp-on", { value: true })
    .delay("settle", 600)
    .command("dim", { value: 40 })
    .notify(
      "tell",
      "Hallway light",
      "The hallway light is on for the evening."
    );
  return runEntry(hallway, {
    id: id("arn", 19),
    cause: { kind: "manual" },
    matched_trigger_ids: [],
    started_at: start,
    condition_decision: hallwayAdmission(start, false),
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
})();

/**
 * A Run from revision 2, before the wait was shortened and the dimming Step
 * added: the graph draws this snapshot, not the current definition.
 */
export const hallwayOlderRevision = (() => {
  const snapshot = readAutomationDocument(
    JSON.stringify({
      ...hallway.snapshot,
      steps: [
        hallway.snapshot.steps[0],
        { id: "settle", kind: "delay", duration_ms: 300_000 },
        hallway.snapshot.steps[3],
      ],
    })
  ).definition;
  const start = "2026-10-30T17:30:00Z";
  const trace = new Trace(start)
    .command("lamp-on", { value: true })
    .delay("settle", 300)
    .notify(
      "tell",
      "Hallway light",
      "The hallway light is on for the evening."
    );
  return runEntry(
    { id: hallwayId, snapshot, revision: 2 },
    {
      id: id("arn", 5),
      cause: schedule,
      matched_trigger_ids: ["dusk"],
      started_at: start,
      condition_decision: hallwayAdmission(start, false),
      executions: trace.executions,
      status: "succeeded",
      completed_at: trace.now,
    }
  );
})();

/** The same success recorded before value evidence was kept. */
export const hallwayLegacy = (() => {
  const start = "2026-09-30T17:30:00Z";
  const trace = new Trace(start)
    .command("lamp-on", { value: true })
    .delay("settle", 600)
    .command("dim", { value: 40 })
    .notify(
      "tell",
      "Hallway light",
      "The hallway light is on for the evening."
    );
  const executions = trace.executions.map((execution) => {
    if (
      execution.kind === "command" &&
      !("value_failure" in execution.evidence)
    ) {
      const { inputs: _inputs, ...evidence } = execution.evidence;
      return { ...execution, evidence } as Execution;
    }
    return execution;
  });
  return runEntry(hallway, {
    id: id("arn", 6),
    cause: schedule,
    matched_trigger_ids: ["dusk"],
    started_at: start,
    condition_decision: hallwayAdmission(start, false),
    executions,
    status: "succeeded",
    completed_at: trace.now,
    data_evidence: "legacy_unavailable",
  });
})();

// Porch light on motion

const porch = { id: porchId, snapshot: porchDocument.definition };
const motion = (emitted: string): AutomationAdmissionCause => ({
  kind: "device_fact",
  fact: {
    fact_id: id("fct", 7),
    family: "observation",
    entity_id: entityId(701),
    emitted_at: emitted,
    observation_id: id("obs", 7),
    disposition: "applied",
    value: true,
    previous_value: false,
  },
});

/** Dark outside: the Yes side ran. */
export const porchDark = (() => {
  const start = "2026-11-09T04:12:04Z";
  const trace = new Trace(start)
    .ifStep("dark", "then", [{ id: "dim-outside", entity: 703, value: 4 }])
    .command("porch-on", { value: true })
    .delay("hold", 120)
    .command("porch-off", { value: false });
  return runEntry(porch, {
    id: id("arn", 8),
    cause: motion(start),
    matched_trigger_ids: ["motion"],
    started_at: start,
    condition_decision: { mode: "not_configured", bypass_requested: false },
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
})();

/** Light outside but the house locked: the No side sent the message. */
export const porchLight = (() => {
  const start = "2026-11-08T19:41:10Z";
  const trace = new Trace(start)
    .ifStep("dark", "else", [{ id: "dim-outside", entity: 703, value: 40 }])
    .ifStep("locked-up", "then", [
      { id: "door-locked", entity: 705, value: "locked" },
    ])
    .notify(
      "motion-alert",
      "Porch",
      "Motion at the porch while the house is locked."
    );
  return runEntry(porch, {
    id: id("arn", 9),
    cause: motion(start),
    matched_trigger_ids: ["motion"],
    started_at: start,
    condition_decision: { mode: "not_configured", bypass_requested: false },
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
})();

// Goodnight routine

const goodnight = { id: goodnightId, snapshot: goodnightDocument.definition };
const goodnightAdmission = (time: string) =>
  admission(goodnight.snapshot.conditions, time, "true", [
    { id: "someone-home", entity: 713, value: false },
  ]);

export const manualAdmission = (automation: string, startedAt: string) => {
  if (automation === hallwayId) {
    return hallwayAdmission(
      startedAt,
      idleHallwayLamp.value,
      idleHallwayLamp.observed_at
    );
  }
  if (automation === goodnightId) {
    return goodnightAdmission(startedAt);
  }
  return admission(undefined, startedAt, "true", []);
};

const outdoor = (celsius: number) => ({
  id: "below-zero",
  entity: 101,
  value: celsius * 1000,
});

interface NightOptions {
  start: string;
  garage?: "closed" | "stuck";
  outside?: number;
  windows?: boolean;
}
/** A Goodnight trace from the lock to the end, varied by what each check found. */
const night = (trace: Trace, options: NightOptions) => {
  trace
    .variables("mark", { routine: "goodnight" })
    .command("lock", { value: "locked" })
    .ifStep("lock-check", "no_match", [
      { id: "not-locked", entity: 705, value: "locked" },
    ]);
  if (options.garage === "stuck") {
    trace
      .read("garage-position", 706, 100)
      .ifStep("garage-open", "then", [
        { id: "garage-up", entity: 706, value: 100 },
      ])
      .command("close-garage", { position: 0 }, "dispatched")
      .delay("garage-wait", 30)
      .ifStep("garage-still-open", "then", [
        { id: "garage-still-up", entity: 706, value: 100 },
      ])
      .notify("garage-alert", "Garage door", "The garage door is still open.");
  } else {
    trace
      .read("garage-position", 706, 0)
      .ifStep("garage-open", "no_match", [
        { id: "garage-up", entity: 706, value: 0 },
      ]);
  }
  trace
    .command("living-off", { value: false })
    .command("kitchen-off", { value: false })
    .command("tv-off", { value: false });
  const outside = options.outside ?? 9.4;
  if (outside < 0) {
    trace
      .choose("heating", "freezing", [
        { branch: "freezing", leaf: outdoor(outside) },
      ])
      .command("heat-high", { low: 19_000, high: 24_000 });
  } else if (outside < 8) {
    trace
      .choose("heating", "cold", [
        { branch: "freezing", leaf: outdoor(outside) },
        { branch: "cold", leaf: { ...outdoor(outside), id: "below-eight" } },
      ])
      .command("heat-mid", { low: 18_000, high: 24_000 });
  } else {
    trace
      .choose("heating", "default", [
        { branch: "freezing", leaf: outdoor(outside) },
        { branch: "cold", leaf: { ...outdoor(outside), id: "below-eight" } },
      ])
      .command("heat-low", { low: 17_000, high: 24_000 });
  }
  trace
    .ifStep("guest-mode", "else", [{ id: "guests", entity: 714, value: false }])
    .command("hallway-off", { value: false })
    .ifStep("porch-on", "no_match", [
      { id: "porch-lit", entity: 702, value: false },
    ])
    .delay("settle", 600)
    .ifStep("windows-open", "no_match", [
      { id: "window-open", entity: 715, value: false },
    ])
    .notify("goodnight", "Goodnight", "The house is settled.");
  return trace;
};
const nightly = (
  n: number,
  options: NightOptions,
  cause: AutomationAdmissionCause = schedule,
  matched = ["nightly"]
) => {
  const trace = night(new Trace(options.start), options);
  return runEntry(goodnight, {
    id: id("arn", n),
    cause,
    matched_trigger_ids: matched,
    started_at: options.start,
    condition_decision: goodnightAdmission(options.start),
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
};

/** Every check found nothing to do: lights off, heating set, goodnight sent. */
export const goodnightClean = nightly(10, { start: "2026-11-09T03:30:00Z" });

/** The garage was open; closing was sent but not confirmed, and it stayed open. */
export const goodnightGarage = nightly(11, {
  start: "2026-11-08T03:30:00Z",
  garage: "stuck",
});

/** A cold night: the heating check took its second choice. */
export const goodnightCold = nightly(12, {
  start: "2026-11-07T03:30:00Z",
  outside: 3,
});

/** Started early from the bedside button. */
export const goodnightBedside = nightly(
  13,
  { start: "2026-11-06T02:48:12Z" },
  {
    kind: "device_fact",
    fact: {
      fact_id: id("fct", 13),
      family: "entity_event",
      entity_id: entityId(704),
      event_id: id("evt", 13),
      name: "single_press",
      emitted_at: "2026-11-06T02:48:12Z",
    },
  },
  ["bedside"]
);

/** Locking failed: the lock was unavailable, so nothing after it ran. */
export const goodnightLockFailed = (() => {
  const start = "2026-11-05T03:30:00Z";
  const trace = new Trace(start)
    .variables("mark", { routine: "goodnight" })
    .command("lock", { value: "locked" }, { failed: "entity_unavailable" });
  return runEntry(goodnight, {
    id: id("arn", 14),
    cause: schedule,
    matched_trigger_ids: ["nightly"],
    started_at: start,
    condition_decision: goodnightAdmission(start),
    executions: trace.executions,
    status: "failed",
    completed_at: trace.now,
    failure_code: "entity_unavailable",
  });
})();

/** Started by hand with the admission check bypassed. */
export const goodnightManual = (() => {
  const start = "2026-11-04T01:05:00Z";
  const trace = night(new Trace(start), { start });
  return runEntry(goodnight, {
    id: id("arn", 15),
    cause: { kind: "manual" },
    matched_trigger_ids: [],
    started_at: start,
    condition_decision: goodnight.snapshot.conditions
      ? {
          mode: "bypassed",
          bypass_requested: true,
          snapshot: goodnight.snapshot.conditions,
        }
      : { mode: "not_configured", bypass_requested: false },
    executions: trace.executions,
    status: "succeeded",
    completed_at: trace.now,
  });
})();

/** Hearth restarted during the ten-minute wait; nothing resumes after a restart. */
export const goodnightInterrupted = (() => {
  const start = "2026-11-03T03:30:00Z";
  const trace = night(new Trace(start), { start });
  const cut = trace.executions.findIndex(
    (execution) => execution.step_id === "settle"
  );
  const kept = trace.executions.slice(0, cut);
  const [interrupted] = new Trace(kept.at(-1)?.completed_at ?? start).delay(
    "settle",
    600,
    { interrupted: "core_restarted" }
  ).executions;
  const executions = [...kept, { ...interrupted, sequence: cut } as Execution];
  return runEntry(goodnight, {
    id: id("arn", 16),
    cause: schedule,
    matched_trigger_ids: ["nightly"],
    started_at: start,
    condition_decision: goodnightAdmission(start),
    executions,
    status: "interrupted",
    completed_at: interrupted.completed_at ?? start,
    failure_code: "core_restarted",
  });
})();

/** The Porch light off child, started by the Goodnight routine's Step. */
export const porchOffInvoked = (() => {
  const snapshot = readAutomationDocument(
    JSON.stringify({
      name: "Porch light off",
      enabled: false,
      triggers: [],
      steps: [
        {
          id: "off",
          kind: "command",
          entity_id: entityId(702),
          operation: "set",
          parameters: { value: false },
        },
      ],
    })
  ).definition;
  const start = "2026-11-02T03:31:30Z";
  const trace = new Trace(start).command("off", { value: false });
  return runEntry(
    { id: porchOffAutomationId, snapshot, revision: 1 },
    {
      id: id("arn", 17),
      cause: {
        kind: "invocation",
        parent_automation_id: goodnightId,
        parent_run_id: id("arn", 18),
        parent_step_id: "porch-routine",
      },
      matched_trigger_ids: [],
      started_at: start,
      condition_decision: { mode: "not_configured", bypass_requested: false },
      executions: trace.executions,
      status: "succeeded",
      completed_at: trace.now,
    }
  );
})();

/** A Skip with each reason, for the unit tests' admission and start cases. */
export const skipWith = (
  reason:
    | "automation_busy"
    | "stale_fact"
    | "conditions_false"
    | "conditions_unknown"
): AutomationHistoryEntry => {
  const time = "2026-11-09T04:40:00Z";
  const decision: AutomationConditionDecision =
    reason === "conditions_false" || reason === "conditions_unknown"
      ? {
          mode: "evaluated",
          bypass_requested: false,
          snapshot: goodnight.snapshot.conditions as AutomationCondition,
          evaluation:
            reason === "conditions_false"
              ? evaluation(time, "false", [
                  {
                    id: "someone-home",
                    entity: 713,
                    value: true,
                    result: "false",
                    observedAt: at(time, -300),
                  },
                ])
              : {
                  evaluated_at: time,
                  result: "unknown",
                  nodes: [
                    {
                      id: "someone-home",
                      kind: "entity_state",
                      result: "unknown",
                      unknown_reason: "state_missing",
                    },
                  ],
                },
        }
      : {
          mode: "not_evaluated",
          bypass_requested: false,
          snapshot: goodnight.snapshot.conditions as AutomationCondition,
        };
  return {
    kind: "skip",
    skip: {
      id: id("ask", 20),
      automation_id: goodnightId,
      automation_name: goodnight.snapshot.name,
      revision: 3,
      cause: {
        kind: "device_fact",
        fact: {
          fact_id: id("fct", 20),
          family: "entity_event",
          entity_id: entityId(704),
          event_id: id("evt", 20),
          name: "single_press",
          emitted_at: reason === "stale_fact" ? at(time, -600) : time,
        },
      },
      condition_decision: decision,
      matched_triggers: goodnight.snapshot.triggers.filter(
        (trigger) => trigger.id === "bedside"
      ),
      reason,
      skipped_at: time,
    },
  };
};

/** The documents the stories pair with their history, at the revision each Run used. */
export const runDocuments: Record<string, AutomationDocument> = {
  hallway: hallwayDocument,
  porch: porchDocument,
  goodnight: goodnightDocument,
};

/** The night's opening Steps, through closing the open garage, then its 30-second wait ending as `end`. */
const garageWait = (start: string, end: "running" | { interrupted: string }) =>
  new Trace(start)
    .variables("mark", { routine: "goodnight" })
    .command("lock", { value: "locked" })
    .ifStep("lock-check", "no_match", [
      { id: "not-locked", entity: 705, value: "locked" },
    ])
    .read("garage-position", 706, 100)
    .ifStep("garage-open", "then", [
      { id: "garage-up", entity: 706, value: 100 },
    ])
    .command("close-garage", { position: 0 }, "dispatched")
    .delay("garage-wait", 30, end);

/** Hearth restarted during the wait inside the garage check: a stop two levels down. */
export const goodnightGarageStopped = (() => {
  const start = "2026-11-02T03:30:00Z";
  const trace = garageWait(start, { interrupted: "core_restarted" });
  return runEntry(goodnight, {
    id: id("arn", 17),
    cause: schedule,
    matched_trigger_ids: ["nightly"],
    started_at: start,
    condition_decision: goodnightAdmission(start),
    executions: trace.executions,
    status: "interrupted",
    completed_at: trace.now,
    failure_code: "core_restarted",
  });
})();

/** Tonight's Run, still inside the wait after closing the garage. */
export const goodnightRunning = (() => {
  const start = "2026-11-09T09:58:00Z";
  const trace = garageWait(start, "running");
  return runEntry(goodnight, {
    id: id("arn", 18),
    cause: schedule,
    matched_trigger_ids: ["nightly"],
    started_at: start,
    condition_decision: goodnightAdmission(start),
    executions: trace.executions,
    status: "running",
  });
})();
