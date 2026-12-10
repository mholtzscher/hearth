import { describe, expect, it } from "vitest";

import {
  goodnightClean,
  goodnightLockFailed,
  hallwayFailed,
  hallwayRunning,
  hallwaySucceeded,
  goodnightInterrupted,
  skipWith,
} from "../../../.storybook/automation-run-fixtures";
import type {
  AutomationBranchCondition,
  AutomationDefinition,
  AutomationStep,
  AutomationStepExecution,
  Entity,
} from "../../api/types";
import {
  admissionWords,
  causeWords,
  executionWords,
  phraseText,
  readingsPhrase,
  runSummary,
  runTime,
  startSkipWords,
} from "./plain-run-wording";
import type { RunWords } from "./plain-run-wording";
import { plainSchedule } from "./plain-wording";
import type { Phrase, PlainFacts } from "./plain-wording";

const entity = (
  id: string,
  type: string,
  name: string,
  quantities?: Entity["quantities"],
  support: Record<string, unknown> = {}
): Entity => ({
  id,
  device_id: "dev_test",
  adapter_id: "adapter_test",
  adapter_name: name,
  name_override: null,
  name,
  type: `hearth.${type}/v1`,
  enabled: true,
  availability: {
    status: "available",
    source: "adapter",
    since: "2026-11-09T10:00:00Z",
    evidence_at: "2026-11-09T10:00:00Z",
  },
  support: { state: support, operations: {} },
  quantities,
  state: null,
});
const entities = [
  entity("lamp", "power", "Lamp"),
  entity("lock", "lock", "Lock"),
  entity("garage", "cover", "Garage door", {
    "/position": { unit: "%", label: "%", fraction_digits: 0 },
  }),
  entity("outside", "temperature", "Outdoor temperature", {
    "": { unit: "Cel", label: "°C", fraction_digits: 1 },
  }),
  entity("us-outside", "temperature", "Porch temperature", {
    "": { unit: "[degF]", label: "°F", fraction_digits: 1 },
  }),
  entity("attic", "temperature", "Attic temperature", {
    "": { unit: "K", label: "K", fraction_digits: 1 },
  }),
  entity("button", "enumevent", "Button"),
  entity("air", "binarysensor", "Office air sensor"),
  entity(
    "co2",
    "numericsensor",
    "Bedroom CO2",
    { "": { unit: "ppm", label: "ppm", fraction_digits: 0 } },
    { unit: "ppm" }
  ),
];
const facts: PlainFacts = {
  entity: (id) => entities.find((item) => item.id === id),
  destinationName: () => "Household",
};
const text = (phrase: Phrase | undefined) =>
  phrase &&
  phraseText(
    phrase,
    (id) => facts.entity(id)?.name,
    () => "Porch light off"
  );
const now = new Date("2026-11-09T10:00:30Z");
/** The household zone the fixtures use; deliberately not UTC or the test runner's zone. */
const zone = "America/New_York";
const started = "2026-11-09T09:58:00Z";
const finished = "2026-11-09T09:58:02Z";

const snapshot: AutomationDefinition = {
  name: "Test",
  enabled: true,
  triggers: [],
  steps: [
    { id: "wait", kind: "delay", duration_ms: 600_000 },
    { id: "child", kind: "sub_automation", automation_id: "aut_child" },
  ],
};
const stepOf = (id: string) =>
  snapshot.steps.find((step) => step.id === id) as AutomationStep | undefined;
const words = (execution: AutomationStepExecution) => {
  const result = executionWords(facts, execution, snapshot, stepOf, now, zone);
  return {
    ...result,
    evidence: text(result.evidence),
    at: undefined,
  } as Omit<RunWords, "evidence"> & { evidence?: string };
};
/** An If Step from its Condition's JSON, as Core would send it. */
const ifStep = (id: string, condition: string): AutomationStep =>
  JSON.parse(
    `{"id":"${id}","kind":"if","conditions":${condition},"then":[{"id":"x","kind":"delay","duration_ms":1000}]}`
  );
const homeReading = (value: boolean, result: "true" | "false") => [
  {
    id: "home",
    kind: "entity_state" as const,
    result,
    selected_value: value,
    observation_id: "obs_1",
    observed_at: started,
  },
];
const summaryNames = (id: string) =>
  ({
    "lamp-on": "Turn on Lamp",
    lock: "Lock Front door",
    settle: "Wait 10 minutes",
  })[id] ?? id;

const command = (
  fields: Partial<Extract<AutomationStepExecution, { kind: "command" }>>
) =>
  ({
    step_id: "act",
    sequence: 0,
    kind: "command",
    phase: "succeeded",
    started_at: started,
    completed_at: finished,
    evidence: { command_id: "cmd_1", correlation_id: "cor_1" },
    ...fields,
  }) as AutomationStepExecution;

describe(executionWords, () => {
  it.each<[string, AutomationStepExecution, Record<string, unknown>]>([
    [
      "a Command an observation confirmed",
      command({
        evidence: {
          verified_command_id: "cmd_1",
          command_outcome: "satisfied",
        },
      }),
      {
        tone: "ok",
        outcome: "Done",
        evidence: "Confirmed by the device's report",
      },
    ],
    [
      "a Command sent without confirmation by design",
      command({
        evidence: {
          verified_command_id: "cmd_1",
          command_outcome: "dispatched",
        },
      }),
      {
        tone: "ok",
        outcome: "Done",
        evidence: "Sent; this kind of change isn't confirmed",
      },
    ],
    [
      "a Command with no recorded outcome",
      command({ evidence: { command_id: "cmd_1" } }),
      { tone: "ok", outcome: "Done" },
    ],
    [
      "an unavailable device",
      command({
        phase: "failed",
        evidence: { reason_code: "entity_unavailable" },
      }),
      {
        tone: "error",
        outcome: "Failed",
        evidence: "The device was unavailable, so nothing confirmed it",
        code: "entity_unavailable",
      },
    ],
    [
      "a timeout",
      command({
        phase: "failed",
        evidence: { reason_code: "outcome_timeout" },
      }),
      {
        tone: "error",
        outcome: "Failed",
        evidence: "Sent, but no confirmation arrived in time",
        code: "outcome_timeout",
      },
    ],
    [
      "an unexplained failure code, shown exactly",
      command({ phase: "failed", evidence: { reason_code: "new_code" } }),
      { tone: "error", outcome: "Failed", code: "new_code" },
    ],
    [
      "parameters that could not be resolved",
      command({
        phase: "failed",
        evidence: {
          value_failure: {
            failure_code: "expression_type",
            field: "parameters",
          },
        },
      } as never),
      {
        tone: "error",
        outcome: "Failed",
        evidence: "Couldn't work out what to send",
        code: "expression_type · parameters",
      },
    ],
    [
      "a Command stopped by a restart",
      command({
        phase: "interrupted",
        evidence: { reason_code: "core_restarted" },
      }),
      {
        tone: "warn",
        outcome: "Stopped",
        evidence: "Hearth restarted",
        code: "core_restarted",
      },
    ],
    [
      "a Command in flight",
      command({ phase: "running", completed_at: undefined } as never),
      {
        tone: "info",
        outcome: "Running",
        evidence: "Waiting for the result",
        pending: true,
      },
    ],
    [
      "a finished wait",
      {
        step_id: "wait",
        sequence: 0,
        kind: "delay",
        phase: "succeeded",
        started_at: started,
        completed_at: "2026-11-09T10:08:00Z",
        evidence: {},
      },
      { tone: "ok", outcome: "Done", evidence: "Waited 10 minutes" },
    ],
    [
      "an interrupted wait",
      {
        step_id: "wait",
        sequence: 0,
        kind: "delay",
        phase: "interrupted",
        started_at: started,
        completed_at: finished,
        evidence: { reason_code: "core_stopping" },
      },
      {
        tone: "warn",
        outcome: "Stopped",
        evidence: "Hearth was shutting down",
        code: "core_stopping",
      },
    ],
    [
      "an accepted notification",
      {
        step_id: "tell",
        sequence: 0,
        kind: "notification",
        phase: "succeeded",
        started_at: started,
        completed_at: finished,
        evidence: { attempt_id: "nat_1", outcome: "accepted" },
      },
      {
        tone: "ok",
        outcome: "Sent",
        evidence: "Accepted by the provider; delivery isn't confirmed",
      },
    ],
    [
      "a notification whose acceptance is unknown",
      {
        step_id: "tell",
        sequence: 0,
        kind: "notification",
        phase: "failed",
        started_at: started,
        completed_at: finished,
        evidence: {
          attempt_id: "nat_1",
          outcome: "unknown",
          reason_code: "reply_lost",
        },
      },
      {
        tone: "warn",
        outcome: "May have been sent",
        evidence: "Hearth couldn't confirm the provider accepted it",
        code: "reply_lost",
      },
    ],
    [
      "a rejected notification",
      {
        step_id: "tell",
        sequence: 0,
        kind: "notification",
        phase: "failed",
        started_at: started,
        completed_at: finished,
        evidence: {
          attempt_id: "nat_1",
          outcome: "rejected",
          reason_code: "provider_rejected",
        },
      },
      {
        tone: "error",
        outcome: "Failed",
        evidence: "The provider rejected it",
        code: "provider_rejected",
      },
    ],
    [
      "a child Run that finished",
      {
        step_id: "child",
        sequence: 0,
        kind: "sub_automation",
        phase: "succeeded",
        started_at: started,
        completed_at: finished,
        evidence: { child_run_id: "arn_child" },
      },
      { tone: "ok", outcome: "Done", evidence: "Its Run finished" },
    ],
    [
      "a child that was busy",
      {
        step_id: "child",
        sequence: 0,
        kind: "sub_automation",
        phase: "failed",
        started_at: started,
        completed_at: finished,
        evidence: { reason_code: "automation_busy" },
      },
      {
        tone: "error",
        outcome: "Failed",
        evidence: "Didn't start: it was already running",
        code: "automation_busy",
      },
    ],
    [
      "a child Run that failed",
      {
        step_id: "child",
        sequence: 0,
        kind: "sub_automation",
        phase: "failed",
        started_at: started,
        completed_at: finished,
        evidence: {
          child_run_id: "arn_child",
          reason_code: "automation_run_failed",
          child_status: "failed",
          child_failure_code: "entity_unavailable",
        },
      },
      {
        tone: "error",
        outcome: "Failed",
        evidence: "Its Run failed",
        code: "entity_unavailable",
      },
    ],
    [
      "a Function, quietly",
      {
        step_id: "call",
        sequence: 0,
        kind: "function",
        phase: "succeeded",
        started_at: started,
        completed_at: finished,
        evidence: {
          invocation_id: "inv_1",
          catalog_revision: "r1",
          invocation_outcome: "succeeded",
          output: {},
        },
      },
      { tone: "ok", outcome: "Done" },
    ],
    [
      "a Function whose result is unknown",
      {
        step_id: "call",
        sequence: 0,
        kind: "function",
        phase: "failed",
        started_at: started,
        completed_at: finished,
        evidence: {
          invocation_id: "inv_1",
          invocation_outcome: "unknown",
          reason_code: "reply_lost",
        },
      },
      {
        tone: "warn",
        outcome: "Result unknown",
        evidence: "It may have taken effect",
        code: "reply_lost",
      },
    ],
  ])("words %s", (_, execution, expected) => {
    expect(words(execution)).toMatchObject(expected);
  });

  it("says until when a running wait waits, in local time", () => {
    const result = executionWords(
      facts,
      {
        step_id: "wait",
        sequence: 0,
        kind: "delay",
        phase: "running",
        started_at: started,
        evidence: {},
      },
      snapshot,
      stepOf,
      now,
      zone
    );
    expect(text(result.evidence)).toBe(
      `Waiting until ${runTime("2026-11-09T10:08:00Z", now, zone)}`
    );
    expect(result.pending).toBeTruthy();
  });

  it("answers a check with the value it read", () => {
    const step = ifStep(
      "garage-open",
      '{"id":"garage-up","kind":"entity_state","entity_id":"garage","value_pointer":"/position","operator":"gt","operand":0}'
    );
    const result = executionWords(
      facts,
      {
        step_id: "garage-open",
        sequence: 0,
        kind: "if",
        phase: "succeeded",
        started_at: started,
        completed_at: started,
        evidence: {
          outcome: "then",
          evaluations: [
            {
              evaluation: {
                evaluated_at: started,
                result: "true",
                nodes: [
                  {
                    id: "garage-up",
                    kind: "entity_state",
                    result: "true",
                    selected_value: 40,
                    observation_id: "obs_1",
                    observed_at: started,
                  },
                ],
              },
            },
          ],
        },
      },
      snapshot,
      () => step,
      now,
      zone
    );
    expect([result.outcome, text(result.evidence)]).toStrictEqual([
      "Yes",
      "Garage door was 40 % open",
    ]);
  });

  it("names which Choose alternative matched", () => {
    const step: AutomationStep = {
      id: "heating",
      kind: "choose",
      branches: ["freezing", "cold"].map((id, index) => ({
        id,
        conditions: {
          id: `below-${index}`,
          kind: "entity_state",
          entity_id: "outside",
          value_pointer: "",
          operator: "lt",
          operand: index === 0 ? 0 : 8000,
        },
        steps: [{ id: `heat-${id}`, kind: "delay", duration_ms: 1000 }],
      })),
    };
    const node = (id: string, result: "true" | "false") => ({
      evaluation: {
        evaluated_at: started,
        result,
        nodes: [
          {
            id,
            kind: "entity_state" as const,
            result,
            selected_value: 3000,
            observation_id: "obs_1",
            observed_at: started,
          },
        ],
      },
    });
    const result = executionWords(
      facts,
      {
        step_id: "heating",
        sequence: 0,
        kind: "choose",
        phase: "succeeded",
        started_at: started,
        completed_at: started,
        evidence: {
          outcome: "branch",
          selected_branch_id: "cold",
          evaluations: [
            { branch_id: "freezing", ...node("below-0", "false") },
            { branch_id: "cold", ...node("below-1", "true") },
          ],
        },
      },
      snapshot,
      () => step,
      now,
      zone
    );
    expect([result.outcome, text(result.evidence)]).toStrictEqual([
      "Choice 2 of 2 matched",
      "Outdoor temperature was 3 °C",
    ]);
  });

  it("says why a check could not answer, with its code", () => {
    const result = executionWords(
      facts,
      {
        step_id: "check",
        sequence: 0,
        kind: "if",
        phase: "failed",
        started_at: started,
        completed_at: started,
        evidence: {
          outcome: "unknown",
          failure_code: "branch_condition_unknown",
          evaluations: [
            {
              evaluation: {
                evaluated_at: started,
                result: "unknown",
                nodes: [
                  {
                    id: "is-on",
                    kind: "entity_state",
                    result: "unknown",
                    unknown_reason: "entity_missing",
                  },
                ],
              },
            },
          ],
        },
      },
      snapshot,
      () =>
        ifStep(
          "check",
          '{"id":"is-on","kind":"entity_state","entity_id":"lamp","value_pointer":"","operator":"eq","operand":true}'
        ),
      now,
      zone
    );
    expect([result.tone, text(result.evidence), result.code]).toStrictEqual([
      "error",
      "Couldn't answer: a reading was missing or too old. Lamp no longer exists",
      "branch_condition_unknown",
    ]);
  });
});

describe(readingsPhrase, () => {
  const lamp: AutomationBranchCondition = {
    id: "lamp",
    kind: "entity_state",
    entity_id: "lamp",
    value_pointer: "",
    operator: "eq",
    operand: true,
  };

  it("words a yes/no reading and falls back to the exact value for one it cannot word", () => {
    expect(
      text(
        readingsPhrase(facts, lamp, [
          {
            id: "lamp",
            kind: "entity_state",
            result: "true",
            selected_value: true,
            observation_id: "obs_1",
            observed_at: started,
          },
        ])
      )
    ).toBe("Lamp was on");
    expect(
      text(
        readingsPhrase(facts, lamp, [
          {
            id: "lamp",
            kind: "entity_state",
            result: "unknown",
            unknown_reason: "type_mismatch",
            selected_value: "yes",
            observation_id: "obs_1",
            observed_at: started,
          },
        ])
      )
    ).toBe("Lamp reported an unexpected value");
    expect(
      text(
        readingsPhrase(facts, { ...lamp, value_pointer: "/battery" }, [
          {
            id: "lamp",
            kind: "entity_state",
            result: "false",
            selected_value: 12,
            observation_id: "obs_1",
            observed_at: started,
          },
        ])
      )
    ).toBe("Lamp read 12");
  });
});

describe(causeWords, () => {
  const causeTriggers = [
    {
      id: "held",
      kind: "held_state" as const,
      entity_id: "lock",
      comparisons: [
        { value_pointer: "", operator: "eq" as const, operand: "unlocked" },
      ],
      for_seconds: 300,
    },
    {
      id: "air-offline",
      kind: "held_availability" as const,
      entity_id: "air",
      statuses: ["unavailable" as const, "unknown" as const],
      for_seconds: 3600,
    },
    {
      id: "co2-unusual",
      kind: "held_baseline" as const,
      entity_id: "co2",
      value_pointer: "",
      direction: "above" as const,
      deviations: 3.5,
      for_seconds: 1800,
    },
    {
      id: "porch-cold",
      kind: "held_baseline" as const,
      entity_id: "us-outside",
      value_pointer: "",
      direction: "below" as const,
      deviations: 3,
      for_seconds: 1800,
    },
    {
      id: "attic-cold",
      kind: "held_baseline" as const,
      entity_id: "attic",
      value_pointer: "",
      direction: "below" as const,
      deviations: 3,
      for_seconds: 1800,
    },
  ];
  const availabilityCause: Parameters<typeof causeWords>[1] = {
    kind: "held_availability",
    evidence: {
      trigger_id: "air-offline",
      started_at: "2026-11-09T09:00:00Z",
      due_at: "2026-11-09T10:00:00Z",
      status: "unavailable",
      reason_code: "device_unreachable",
    },
  };

  it.each<[string, Parameters<typeof causeWords>[1], string]>([
    ["a schedule", { kind: "schedule" }, "Started by its schedule"],
    ["a manual start", { kind: "manual" }, "Started by hand"],
    [
      "a parent Automation",
      {
        kind: "invocation",
        parent_automation_id: "aut_parent",
        parent_run_id: "arn_parent",
        parent_step_id: "child",
      },
      "Started by another Automation",
    ],
    [
      "an Entity Event",
      {
        kind: "device_fact",
        fact: {
          fact_id: "fct_1",
          family: "entity_event",
          entity_id: "button",
          event_id: "evt_1",
          name: "single_press",
          emitted_at: started,
        },
      },
      "Started when Button sent “single press”",
    ],
    [
      "an Observation",
      {
        kind: "device_fact",
        fact: {
          fact_id: "fct_1",
          family: "observation",
          entity_id: "lamp",
          observation_id: "obs_1",
          disposition: "applied",
          value: true,
          emitted_at: started,
        },
      },
      "Started when Lamp reported on",
    ],
    [
      "an Observation it cannot word",
      {
        kind: "device_fact",
        fact: {
          fact_id: "fct_1",
          family: "observation",
          entity_id: "unknown",
          observation_id: "obs_1",
          disposition: "applied",
          value: 3,
          emitted_at: started,
        },
      },
      "Started by a report from unknown",
    ],
    [
      "a held State",
      {
        kind: "held_state",
        evidence: { trigger_id: "held", started_at: started, due_at: finished },
      },
      "Started: Lock has been unlocked for 5 minutes",
    ],
    [
      "a held availability",
      availabilityCause,
      "Started: Office air sensor has been unavailable or unknown for 1 hour; unavailable (device_unreachable)",
    ],
    [
      "a held availability with an empty reason code",
      {
        kind: "held_availability",
        evidence: {
          trigger_id: "air-offline",
          started_at: started,
          due_at: finished,
          status: "unknown",
          reason_code: "",
        },
      },
      "Started: Office air sensor has been unavailable or unknown for 1 hour; unknown",
    ],
    [
      "a held availability whose Trigger is no longer listed",
      {
        kind: "held_availability",
        evidence: {
          trigger_id: "gone",
          started_at: started,
          due_at: finished,
          status: "unknown",
          reason_code: "",
        },
      },
      "Started after a held availability: unknown",
    ],
    [
      "a held Baseline",
      {
        kind: "held_baseline",
        evidence: {
          trigger_id: "co2-unusual",
          started_at: started,
          due_at: finished,
          value: 2104,
          threshold: 1561,
          baseline: {
            hour_start: started,
            center: 1198,
            spread: 104,
            samples: 12,
            from: "2026-10-28T10:00:00Z",
          },
        },
      },
      "Started: Bedroom CO2 has stayed more than 3.5 deviations above its Baseline for 30 minutes. Reading 2,104 ppm against a threshold of 1,561 ppm (Baseline 1,198 ± 104 ppm from 12 earlier days)",
    ],
    [
      "a held Baseline in the household's Fahrenheit",
      {
        kind: "held_baseline",
        evidence: {
          trigger_id: "porch-cold",
          started_at: started,
          due_at: finished,
          value: 21_500,
          threshold: 24_000,
          baseline: {
            hour_start: started,
            center: 20_000,
            spread: 5000,
            samples: 12,
            from: "2026-10-28T10:00:00Z",
          },
        },
      },
      "Started: Porch temperature has stayed more than 3 deviations below its Baseline for 30 minutes. Reading 70.7 °F against a threshold of 75.2 °F (Baseline 68 ± 9 °F from 12 earlier days)",
    ],
    [
      "a held Baseline with no display conversion",
      {
        kind: "held_baseline",
        evidence: {
          trigger_id: "attic-cold",
          started_at: started,
          due_at: finished,
          value: 21_500,
          threshold: 24_000,
          baseline: {
            hour_start: started,
            center: 20_000,
            spread: 5000,
            samples: 12,
            from: "2026-10-28T10:00:00Z",
          },
        },
      },
      "Started: Attic temperature has stayed more than 3 deviations below its Baseline for 30 minutes. Reading 21,500 mCel against a threshold of 24,000 mCel (Baseline 20,000 ± 5,000 mCel from 12 earlier days)",
    ],
    [
      "a held Baseline whose Trigger is no longer listed",
      {
        kind: "held_baseline",
        evidence: {
          trigger_id: "gone",
          started_at: started,
          due_at: finished,
          value: 2104,
          threshold: 1561,
          baseline: {
            hour_start: started,
            center: 1198,
            spread: 104,
            samples: 12,
            from: "2026-10-28T10:00:00Z",
          },
        },
      },
      "Started after a held Baseline. Reading 2,104 against a threshold of 1,561 (Baseline 1,198 ± 104 from 12 earlier days)",
    ],
  ])("words %s", (_, cause, expected) => {
    expect(text(causeWords(facts, cause, causeTriggers))).toBe(expected);
  });

  it("places a held availability's evidence in household time", () => {
    expect(
      text(
        causeWords(facts, availabilityCause, causeTriggers, "America/New_York")
      )
    ).toBe(
      "Started: Office air sensor has been unavailable or unknown for 1 hour; unavailable (device_unreachable) at 5:00 AM, held since 4:00 AM"
    );
  });

  it("dates a multi-day hold's two ends on their household days", () => {
    const cause: Parameters<typeof causeWords>[1] = {
      kind: "held_availability",
      evidence: {
        trigger_id: "air-offline",
        started_at: "2026-11-07T22:00:00Z",
        due_at: "2026-11-09T10:00:00Z",
        status: "unavailable",
        reason_code: "device_unreachable",
      },
    };
    expect(text(causeWords(facts, cause, causeTriggers, zone))).toMatch(
      /unavailable \(device_unreachable\) at Nov\s9,\s5:00\sAM, held since Nov\s7,\s5:00\sPM$/u
    );
  });
});

describe(admissionWords, () => {
  const condition: AutomationBranchCondition = {
    id: "home",
    kind: "entity_state",
    entity_id: "lamp",
    value_pointer: "",
    operator: "eq",
    operand: false,
  };

  it.each<
    [Parameters<typeof admissionWords>[1], boolean, string, string | undefined]
  >([
    ["passed", false, "Yes", "Lamp was off"],
    ["not-passed", true, "No, so nothing happened", "Lamp was on"],
    [
      "bypassed",
      false,
      "Not checked",
      "Started by hand with this check bypassed",
    ],
  ])("answers %s", (admission, value, outcome, evidence) => {
    const result = admissionWords(
      facts,
      admission,
      condition,
      admission === "bypassed"
        ? []
        : homeReading(value, value ? "false" : "true"),
      "10:00 AM"
    );
    expect([result.outcome, text(result.evidence)]).toStrictEqual([
      outcome,
      evidence,
    ]);
  });
});

describe(runSummary, () => {
  it.each([
    [hallwaySucceeded, undefined, "Finished. 4 of 4 steps ran."],
    [hallwayFailed, "lamp-on", "Failed at “Turn on Lamp”. 1 of 4 steps ran."],
    [
      hallwayRunning,
      "settle",
      "Running: “Wait 10 minutes”. 2 of 4 steps so far.",
    ],
    [
      goodnightLockFailed,
      "lock",
      "Failed at “Lock Front door”. 2 of 30 steps ran.",
    ],
    [
      skipWith("conditions_false"),
      undefined,
      "Didn't run: the Only if check said no.",
    ],
    [
      skipWith("automation_busy"),
      undefined,
      "Didn't run: it was already running.",
    ],
  ] as const)("sums up %#", (entry, at, expected) => {
    const total =
      entry.kind === "run" && entry.run.snapshot.steps.length === 4 ? 4 : 30;
    const began =
      entry.kind === "run" ? entry.run.started_at : entry.skip.skipped_at;
    expect(
      runSummary({ entry, at, total, stepName: summaryNames, now, zone })
    ).toBe(`${runTime(began, now, zone)} · ${expected}`);
  });

  it("leads with the time alone for a Run from today", () => {
    expect(
      runSummary({
        entry: hallwayRunning,
        at: "settle",
        total: 4,
        stepName: summaryNames,
        now,
        zone,
      })
    ).toMatch(/^\d{1,2}:\d{2}\s[AP]M · Running/u);
  });

  it("says why an interrupted Run stopped", () => {
    expect(
      runSummary({
        entry: goodnightInterrupted,
        at: "settle",
        total: 30,
        stepName: summaryNames,
        now,
        zone,
      })
    ).toMatch(
      /· Stopped at “Wait 10 minutes”: Hearth restarted\. \d+ of 30 steps ran\.$/u
    );
  });
});

describe(runTime, () => {
  it("shows the time alone on the household's day and adds the date on others", () => {
    expect(runTime("2026-11-09T09:58:00Z", now, zone)).toMatch(/^4:58\sAM$/u);
    expect(runTime("2026-11-03T03:30:00Z", now, zone)).toMatch(
      /^Nov\s2,\s10:30\sPM$/u
    );
  });

  it("uses the household's day, not UTC's, across midnight", () => {
    // 11:30 PM in New York is already the next day in UTC.
    const late = "2026-11-09T04:30:00Z";
    const evening = new Date("2026-11-08T23:00:00Z");
    expect(runTime(late, evening, zone)).toMatch(/^11:30\sPM$/u);
    expect(runTime(late, evening, "UTC")).toMatch(/^Nov\s9,\s4:30\sAM$/u);
  });

  it("reads a scheduled Run at the schedule's own household clock time", () => {
    // The schedule is household wall-clock; the runner's zone is neither UTC nor New York.
    expect(plainSchedule("30 22 * * *")).toMatch(/10:30\sPM$/u);
    const nightly =
      goodnightClean.kind === "run" ? goodnightClean.run.started_at : "";
    expect(runTime(nightly, now, zone)).toMatch(/10:30\sPM$/u);
    expect(
      Intl.DateTimeFormat().resolvedOptions().timeZone === zone
    ).toBeFalsy();
  });

  it("follows a daylight-saving change", () => {
    // New York left daylight saving at 2 AM on Nov 1, 2026.
    expect(runTime("2026-10-31T02:30:00Z", now, zone)).toMatch(
      /^Oct\s30,\s10:30\sPM$/u
    );
    expect(runTime("2026-11-02T03:30:00Z", now, zone)).toMatch(
      /^Nov\s1,\s10:30\sPM$/u
    );
  });
});

describe(startSkipWords, () => {
  it("keeps the Skip reason as its code", () => {
    expect(startSkipWords("automation_busy", "10:00 AM")).toMatchObject({
      tone: "warn",
      outcome: "Skipped: it was already running",
      code: "automation_busy",
    });
  });
});
