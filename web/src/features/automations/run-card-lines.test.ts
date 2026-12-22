// @vitest-environment node
import { describe, expect, it } from "vitest";

import { parseAutomationResponse } from "../../api/automation-json";
import type {
  AutomationConditionEvaluation,
  AutomationStep,
  AutomationStepExecution,
  Entity,
} from "../../api/types";
import { phraseText, runTime } from "./plain-run-wording";
import type { PlainFacts } from "./plain-wording";
import {
  admissionCardLine,
  executionCardLine,
  outcomeName,
  startCardLine,
} from "./run-card-lines";
import type { CardLine } from "./run-card-lines";

const entity = (
  id: string,
  type: string,
  name: string,
  quantities?: Entity["quantities"]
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
  support: { state: {}, operations: {} },
  quantities,
  state: null,
});
const entities = [
  entity("lamp", "power", "Lamp"),
  entity("garage", "cover", "Garage door", {
    "/position": { unit: "%", label: "%", fraction_digits: 0 },
  }),
  entity("outside", "temperature", "Outdoor temperature", {
    "": { unit: "Cel", label: "°C", fraction_digits: 1 },
  }),
];
const facts: PlainFacts = {
  entity: (id) => entities.find((item) => item.id === id),
  destinationName: () => "Household",
};
const now = new Date("2026-11-09T10:00:30Z");
const zone = "America/New_York";
const started = "2026-11-09T09:58:00Z";
const finished = "2026-11-09T09:58:02Z";
const wait: AutomationStep = {
  id: "wait",
  kind: "delay",
  duration_ms: 600_000,
};
/** An If Step from its Condition's JSON, as Core would send it. */
const ifStep = (condition: string): AutomationStep =>
  JSON.parse(
    `{"id":"check","kind":"if","conditions":${condition},"then":[{"id":"x","kind":"delay","duration_ms":1000}]}`
  );
const garageUp = ifStep(
  '{"id":"up","kind":"entity_state","entity_id":"garage","value_pointer":"/position","operator":"gt","operand":0}'
);
const both = ifStep(
  '{"id":"both","kind":"all","children":[{"id":"up","kind":"entity_state","entity_id":"garage","value_pointer":"/position","operator":"gt","operand":0},{"id":"on","kind":"entity_state","entity_id":"lamp","value_pointer":"","operator":"eq","operand":true}]}'
);
const reading = (
  id: string,
  value: unknown,
  result: "true" | "false" = "true"
) => ({
  id,
  kind: "entity_state" as const,
  result,
  selected_value: value,
  observation_id: "obs_1",
  observed_at: started,
});
const evaluation = (
  result: "true" | "false",
  nodes: AutomationConditionEvaluation["nodes"]
): AutomationConditionEvaluation => ({
  evaluated_at: started,
  result,
  nodes,
});

/** A card line as a reader sees it, tone first. */
const say = (cardLine: CardLine | undefined) =>
  cardLine && [
    cardLine.tone,
    phraseText(
      cardLine.words,
      (id) => facts.entity(id)?.name,
      () => "child"
    ),
    ...(cardLine.pending ? ["pending"] : []),
  ];
const sayExecution = (
  execution: AutomationStepExecution,
  step?: AutomationStep
) =>
  say(
    executionCardLine(
      facts,
      execution,
      step ?? (execution.step_id === wait.id ? wait : undefined),
      now,
      zone
    )
  );
const row = (fields: Record<string, unknown>) =>
  ({
    step_id: "act",
    sequence: 0,
    kind: "command",
    phase: "succeeded",
    started_at: started,
    completed_at: finished,
    evidence: {},
    ...fields,
  }) as AutomationStepExecution;

/** A Choose's two readings of 3 °C, with the second answering `cold`. */
const chooseEvaluations = (cold: "true" | "false") => [
  {
    branch_id: "freezing",
    evaluation: evaluation("false", [reading("below-0", 3000, "false")]),
  },
  {
    branch_id: "cold",
    evaluation: evaluation(cold, [reading("below-1", 3000, cold)]),
  },
];

describe(executionCardLine, () => {
  it.each<[string, AutomationStepExecution, string]>([
    [
      "a Command satisfied by a potentially optimistic report",
      row({ evidence: { command_id: "c", command_outcome: "satisfied" } }),
      "Matching state reported",
    ],
    [
      "a wait ending later than the configured delay",
      row({
        kind: "delay",
        step_id: "wait",
        completed_at: "2026-11-09T10:08:07.001Z",
      }),
      `Wait ended at ${new Date("2026-11-09T10:08:07Z").toLocaleTimeString(undefined, { timeZone: zone })}`,
    ],
    [
      "a Function that succeeded",
      row({
        kind: "function",
        evidence: {
          invocation_id: "i",
          catalog_revision: "r",
          invocation_outcome: "succeeded",
          output: {},
        },
      }),
      "Function succeeded",
    ],
    [
      "variables set",
      row({ kind: "set_variables", evidence: { values: { a: 1, b: 2 } } }),
      "Set 2 variables",
    ],
    [
      "a State read with a null fallback",
      row({
        kind: "read_state",
        evidence: {
          read_at: started,
          output: null,
          unusable_reason: "state_missing",
        },
      }),
      "No usable reading",
    ],
    [
      "a child Run that finished",
      row({ kind: "sub_automation", evidence: { child_run_id: "arn" } }),
      "Its Run finished",
    ],
  ])("shows evidence for %s", (_, execution, words) => {
    expect(sayExecution(execution)).toStrictEqual(["ok", words]);
  });

  it("omits an unsafe State output without an exact token", () => {
    expect(
      sayExecution(
        row({
          kind: "read_state",
          evidence: { read_at: started, output: Number.MAX_SAFE_INTEGER + 1 },
        }),
        {
          id: "act",
          kind: "read_state",
          entity_id: "outside",
          value_pointer: "",
        }
      )
    ).toBeUndefined();
  });

  it.each([
    { token: "3000", expected: ["ok", "Outdoor temperature was 3 °C"] },
    { token: "3000.00000000000001", expected: undefined },
  ])(
    "shows Read State output $token only when exact in household units",
    ({ token, expected }) => {
      const { executions } = parseAutomationResponse<{
        executions: AutomationStepExecution[];
      }>(
        `{"executions":[{"step_id":"act","kind":"read_state","phase":"succeeded","started_at":"${started}","completed_at":"${finished}","evidence":{"read_at":"${started}","output":${token},"observation":{"observation_id":"o","observed_at":"${started}"}}}]}`
      );
      expect(
        sayExecution(executions[0], {
          id: "act",
          kind: "read_state",
          entity_id: "outside",
          value_pointer: "",
        })
      ).toStrictEqual(expected);
    }
  );

  it.each<[string, AutomationStepExecution]>([
    ["a reserved Command ID", row({ evidence: { command_id: "c" } })],
    [
      "a notification attempt without an outcome",
      row({ kind: "notification", evidence: { attempt_id: "n" } }),
    ],
    ["a wait missing from the snapshot", row({ kind: "delay" })],
  ])("does not infer an outcome from %s", (_, execution) => {
    expect(sayExecution(execution)).toBeUndefined();
  });

  it.each([undefined, garageUp])(
    "keeps a running wait pending without a delay Step: %j",
    (step) => {
      const execution = row({
        step_id: "check",
        kind: "delay",
        phase: "running",
        completed_at: undefined,
      });
      expect(sayExecution(execution, step)).toStrictEqual([
        "info",
        "Running",
        "pending",
      ]);
    }
  );

  it.each<[string, AutomationStepExecution, (string | undefined)[]]>([
    [
      "a Command sent without confirmation by design",
      row({ evidence: { command_id: "c", command_outcome: "dispatched" } }),
      ["warn", "Command sent · unconfirmed"],
    ],
    [
      "an accepted notification",
      row({
        kind: "notification",
        evidence: { attempt_id: "n", outcome: "accepted" },
      }),
      ["warn", "Message accepted · delivery unknown"],
    ],
    [
      "a running wait, until when",
      row({
        kind: "delay",
        step_id: "wait",
        phase: "running",
        completed_at: undefined,
      }),
      [
        "info",
        `Waiting until ${runTime("2026-11-09T10:08:00Z", now, zone)}`,
        "pending",
      ],
    ],
    [
      "a running Command",
      row({ phase: "running", completed_at: undefined }),
      ["info", "Running", "pending"],
    ],
    [
      "an unavailable device",
      row({ phase: "failed", evidence: { reason_code: "entity_unavailable" } }),
      ["error", "Failed: the device was unavailable"],
    ],
    [
      "a timeout",
      row({ phase: "failed", evidence: { reason_code: "outcome_timeout" } }),
      ["error", "Failed: no confirmation arrived in time"],
    ],
    [
      "a rejection",
      row({ phase: "failed", evidence: { reason_code: "upstream_rejected" } }),
      ["error", "Failed: the device rejected it"],
    ],
    [
      "an unrecognised failure, without a code",
      row({ phase: "failed", evidence: { reason_code: "new_code" } }),
      ["error", "Failed"],
    ],
    [
      "parameters that could not be resolved",
      row({
        phase: "failed",
        evidence: { value_failure: { failure_code: "expression_type" } },
      }),
      ["error", "Failed: couldn't work out what to send"],
    ],
    [
      "a restart",
      row({
        phase: "interrupted",
        evidence: { reason_code: "core_restarted" },
      }),
      ["warn", "Stopped: Hearth restarted"],
    ],
    [
      "a notification whose acceptance is unknown",
      row({
        kind: "notification",
        phase: "failed",
        evidence: { attempt_id: "n", outcome: "unknown" },
      }),
      ["warn", "May have been sent"],
    ],
    [
      "a Function whose result is unknown",
      row({
        kind: "function",
        phase: "failed",
        evidence: { invocation_id: "i", invocation_outcome: "unknown" },
      }),
      ["warn", "Result unknown"],
    ],
    [
      "a child that was busy",
      row({
        kind: "sub_automation",
        phase: "failed",
        evidence: { reason_code: "automation_busy" },
      }),
      ["warn", "Didn't start: it was already running"],
    ],
    [
      "a child Run that failed",
      row({
        kind: "sub_automation",
        phase: "failed",
        evidence: {
          child_run_id: "arn",
          reason_code: "automation_run_failed",
          child_status: "failed",
          child_failure_code: "x",
        },
      }),
      ["error", "Failed: its Run failed"],
    ],
  ])("says %s in one line", (_, execution, expected) => {
    expect(sayExecution(execution)).toStrictEqual(expected);
  });

  it.each<[string, AutomationStepExecution, AutomationStep, string[]]>([
    [
      "the answer and the one reading that decided it",
      row({
        kind: "if",
        evidence: {
          outcome: "then",
          evaluations: [
            { evaluation: evaluation("true", [reading("up", 100)]) },
          ],
        },
      }),
      garageUp,
      ["ok", "Yes · was fully open"],
    ],
    [
      "just the answer when several readings decided it",
      row({
        kind: "if",
        evidence: {
          outcome: "else",
          evaluations: [
            {
              evaluation: evaluation("false", [
                reading("both", false, "false"),
                reading("up", 0, "false"),
                reading("on", true),
              ]),
            },
          ],
        },
      }),
      both,
      ["ok", "No"],
    ],
    [
      "a reading it cannot word as just the answer",
      row({
        kind: "if",
        evidence: {
          outcome: "then",
          evaluations: [
            {
              evaluation: evaluation("true", [
                { id: "e", kind: "expression", result: "true", value: true },
              ]),
            },
          ],
        },
      }),
      ifStep('{"id":"e","kind":"expression","expr":"vars.on"}'),
      ["ok", "Yes"],
    ],
    [
      "a check that could not answer, as a failure",
      row({
        kind: "if",
        phase: "failed",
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
                    id: "up",
                    kind: "entity_state",
                    result: "unknown",
                    unknown_reason: "state_missing",
                  },
                ],
              },
            },
          ],
        },
      }),
      garageUp,
      ["error", "Failed: couldn't answer, a reading was missing"],
    ],
  ])("answers a check with %s", (_, execution, step, expected) => {
    expect(sayExecution(execution, step)).toStrictEqual(expected);
  });

  it("names which choice matched, and when none did", () => {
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
    expect(
      sayExecution(
        row({
          kind: "choose",
          evidence: {
            outcome: "branch",
            selected_branch_id: "cold",
            evaluations: chooseEvaluations("true"),
          },
        }),
        step
      )
    ).toStrictEqual(["ok", "Matched · was 3 °C"]);
    expect(
      sayExecution(
        row({
          kind: "choose",
          evidence: {
            outcome: "no_match",
            evaluations: chooseEvaluations("false"),
          },
        }),
        step
      )
    ).toStrictEqual(["ok", "Otherwise · was 3 °C"]);
  });
});

describe(admissionCardLine, () => {
  const condition = {
    id: "lamp-off",
    kind: "entity_state" as const,
    entity_id: "lamp",
    value_pointer: "",
    operator: "eq" as const,
    operand: false,
  };

  it.each(["9007199254740993", "3000.00000000000001", undefined])(
    "keeps the answer without rounding a reading with source %s",
    (token) => {
      const nodes =
        token === undefined
          ? [reading("warm", Number.MAX_SAFE_INTEGER + 1)]
          : parseAutomationResponse<{
              condition_decision: { evaluation: AutomationConditionEvaluation };
            }>(
              `{"condition_decision":{"evaluation":{"nodes":[{"id":"warm","kind":"entity_state","result":"true","selected_value":${token}}]}}}`
            ).condition_decision.evaluation.nodes;
      const warm = {
        ...condition,
        id: "warm",
        entity_id: "outside",
        operator: "gt" as const,
        operand: 0,
      };
      expect(
        say(admissionCardLine(facts, "passed", warm, nodes, started))
      ).toStrictEqual(["ok", "Yes"]);
    }
  );

  it.each<
    [
      Parameters<typeof admissionCardLine>[1],
      ReturnType<typeof reading>[],
      string[] | undefined,
    ]
  >([
    ["passed", [reading("lamp-off", false)], ["ok", "Yes · was off"]],
    [
      "not-passed",
      [reading("lamp-off", true, "false")],
      ["neutral", "No · was on"],
    ],
    ["unknown", [], ["warn", "Couldn't tell"]],
    ["bypassed", [], ["neutral", "Not checked: started by hand"]],
    ["not-evaluated", [], undefined],
  ])("says %s", (admission, nodes, expected) => {
    expect(
      say(admissionCardLine(facts, admission, condition, nodes, started))
    ).toStrictEqual(expected);
  });
});

describe(startCardLine, () => {
  const single = {
    id: "single",
    kind: "sequence" as const,
    stages: [
      {
        entity_id: "lamp",
        comparisons: [
          { value_pointer: "", operator: "eq" as const, operand: true },
        ],
        for_seconds: 60,
      },
    ],
  };

  it.each<[string, Parameters<typeof startCardLine>, string[] | undefined]>([
    [
      "a schedule, which its Trigger already says",
      [{ kind: "schedule" }, [], undefined],
      undefined,
    ],
    [
      "a Device Fact, which its Trigger already says",
      [
        {
          kind: "device_fact",
          fact: {
            fact_id: "f",
            family: "entity_event",
            entity_id: "lamp",
            event_id: "e",
            name: "press",
            emitted_at: started,
          },
        },
        [],
        undefined,
      ],
      undefined,
    ],
    [
      "a listed single-stage sequence",
      [
        {
          kind: "sequence",
          evidence: {
            trigger_id: "single",
            stages: [
              { started_at: started, due_at: finished, confirmed_at: finished },
            ],
          },
        },
        [single],
        undefined,
      ],
      undefined,
    ],
    [
      "a sequence the card does not list",
      [
        {
          kind: "sequence",
          evidence: {
            trigger_id: "gone",
            stages: [
              { started_at: started, due_at: finished, confirmed_at: finished },
            ],
          },
        },
        [single],
        undefined,
      ],
      ["neutral", "Sequence completed"],
    ],
    [
      "a manual start",
      [{ kind: "manual" }, [], undefined],
      ["neutral", "Started by hand"],
    ],
    [
      "a parent Automation",
      [
        {
          kind: "invocation",
          parent_automation_id: "aut",
          parent_run_id: "arn",
          parent_step_id: "s",
        },
        [],
        undefined,
      ],
      ["neutral", "Started by another Automation"],
    ],
    [
      "a busy Skip",
      [{ kind: "schedule" }, [], "automation_busy"],
      ["warn", "Didn't start: it was already running"],
    ],
    [
      "a stale Skip",
      [{ kind: "schedule" }, [], "stale_fact"],
      ["warn", "Didn't start: the report came too late"],
    ],
    [
      "a Condition Skip, which the admission check tells",
      [{ kind: "schedule" }, [], "conditions_false"],
      undefined,
    ],
  ])("for %s", (_, args, expected) => {
    expect(say(startCardLine(...args))).toStrictEqual(expected);
  });
});

describe("spoken outcomes", () => {
  it("names each state for assistive technology", () => {
    expect(outcomeName).toStrictEqual({
      done: "done",
      failed: "failed",
      running: "running",
      interrupted: "stopped",
      skipped: "skipped",
      "not-reached": "not reached",
      upcoming: "not yet",
    });
  });
});
