import { describe, expect, it } from "vitest";
import { ZodError } from "zod";

import { parseAutomationResponse } from "./automation-json.ts";
import type {
  AutomationDateTimeCondition,
  AutomationDateTimeEvidence,
} from "./types.ts";

const leaf: AutomationDateTimeCondition = {
  id: "night",
  kind: "date_time",
  time: { start: "22:00", end: "06:00" },
  annual: { start: "12-01", end: "01-06" },
  date: { start: "2026-01-06", end: "2026-01-06" },
  months: [1, 2],
  weekdays: ["mon", "tue"],
};
const node: AutomationDateTimeEvidence = {
  id: leaf.id,
  kind: "date_time",
  local_time: "2026-01-06T01:00",
  timezone: "America/New_York",
  offset_seconds: -18_000,
  result: "true",
};
const evaluation = {
  evaluated_at: "2026-01-06T06:00:59.999999999Z",
  nodes: [node],
  result: "true",
};
const decode = (value: unknown) =>
  parseAutomationResponse(JSON.stringify(value));

describe("Automation date and time decoding", () => {
  it.each([
    {},
    { time: null },
    { time: { start: "9:00", end: "10:00" } },
    { time: { start: "12:00", end: "12:00" } },
    { annual: { start: "04-31", end: "05-01" } },
    { date: { start: "0000-01-01", end: "2026-01-01" } },
    { date: { start: "2025-02-29", end: "2026-01-01" } },
    { date: { start: "2026-01-02", end: "2026-01-01" } },
    { weekdays: ["Mon"] },
    { months: [1, 1] },
    { months: [] },
    { months: [13] },
    { months: [1], timezone: "UTC" },
  ])("rejects invalid definition constraints %j", (fields) => {
    const conditions = { id: leaf.id, kind: leaf.kind, ...fields };
    expect(() => decode({ definition: { conditions, steps: [] } })).toThrow(
      ZodError
    );
  });

  it.each([
    { timezone: "" },
    { offset_seconds: -14_400 },
    { offset_seconds: -18_000.5 },
    { result: "unknown" },
    { result: "false" },
    { local_time: "2026-01-06T01:01" },
    { selected_value: true },
    { id: "other" },
  ])("rejects invalid admission evidence %j", (fields) => {
    const decision = {
      snapshot: { kind: "all", children: [leaf] },
      evaluation: { ...evaluation, nodes: [{ ...node, ...fields }] },
    };
    expect(() => decode({ skip: { condition_decision: decision } })).toThrow(
      /date and time evidence|invalid_type|invalid_value|unrecognized_keys|too_small/u
    );
  });

  it.each([
    ["0001-01-01T00:00:00Z", -3600, "0000-12-31T23:00"],
    ["9999-12-31T23:00:00Z", 3600, "+010000-01-01T00"],
  ])("rejects out-of-range local years at %s", (instant, offset, local) => {
    const reading = { ...node, offset_seconds: offset, local_time: local };
    const decision = {
      evaluation: { ...evaluation, evaluated_at: instant, nodes: [reading] },
    };
    expect(() => decode({ condition_decision: decision })).toThrow(ZodError);
  });

  it("rejects unknown snapshot branches even when date evidence is omitted", () => {
    const snapshot = {
      steps: [
        {
          id: "pick",
          kind: "choose",
          branches: [{ id: "a", conditions: leaf, steps: [] }],
        },
      ],
    };
    const entry = {
      branch_id: "missing",
      evaluation: { ...evaluation, nodes: [] },
    };
    const executions = [
      {
        kind: "choose",
        step_id: "pick",
        evidence: { evaluations: [entry] },
      },
    ];
    expect(() => decode({ snapshot, executions })).toThrow(
      "Unknown Automation branch evaluation."
    );
    expect(decode({ executions })).toStrictEqual({ executions });
  });

  it.each([
    [undefined, "a"],
    ["missing", "a"],
    ["pick", undefined],
    ["pick", "missing"],
    ["pick", "b"],
  ])("requires snapshot Step %s and branch %s to match", (step, branch) => {
    const snapshot = {
      steps: [
        {
          id: "pick",
          kind: "choose",
          branches: [
            { id: "a", conditions: { ...leaf, months: [2] }, steps: [] },
            { id: "b", conditions: leaf, steps: [] },
          ],
        },
      ],
    };
    const executions = [
      {
        kind: "choose",
        step_id: step,
        evidence: { evaluations: [{ branch_id: branch, evaluation }] },
      },
    ];
    expect(() => decode({ snapshot, executions })).toThrow(
      "Unknown Automation branch evaluation."
    );
  });

  it.each([
    { timezone: "America/Toronto" },
    { offset_seconds: -14_400, local_time: "2026-01-06T02:00" },
  ])("requires one reading within admission and Choose: %j", (change) => {
    const other = { ...node, ...change, id: "other" };
    const decision = {
      snapshot: {
        kind: "all",
        children: [leaf, { ...leaf, id: other.id }],
      },
      evaluation: { ...evaluation, nodes: [node, other] },
    };
    expect(() => decode({ condition_decision: decision })).toThrow(
      "Inconsistent Automation date and time evidence."
    );

    const first = {
      branch_id: "a",
      evaluation: {
        ...evaluation,
        result: "false",
        nodes: [{ ...node, result: "false" }],
      },
    };
    const second = {
      branch_id: "b",
      evaluation: { ...evaluation, nodes: [other] },
    };
    const choose = {
      kind: "choose",
      step_id: "pick",
      evidence: { evaluations: [first, second] },
    };
    expect(() => decode({ executions: [choose] })).toThrow(
      "Inconsistent Automation date and time evidence."
    );
    const separate = {
      executions: [
        { ...choose, evidence: { evaluations: [first] } },
        { ...choose, step_id: "next", evidence: { evaluations: [second] } },
      ],
    };
    expect(decode(separate)).toStrictEqual(separate);
  });

  it("checks each branch against its own snapshot and recorded local day", () => {
    const run = {
      snapshot: {
        steps: [
          JSON.parse(
            `{"id":"if","kind":"if","conditions":${JSON.stringify(leaf)},"then":[]}`
          ),
          {
            id: "pick",
            kind: "choose",
            branches: [
              {
                id: "a",
                conditions: { ...leaf, weekdays: ["mon"] },
                steps: [],
              },
            ],
          },
        ],
      },
      executions: [
        {
          step_id: "if",
          kind: "if",
          evidence: { evaluations: [{ evaluation }] },
        },
        {
          step_id: "pick",
          kind: "choose",
          evidence: {
            evaluations: [
              {
                branch_id: "a",
                evaluation: {
                  ...evaluation,
                  nodes: [{ ...node, result: "false" }],
                  result: "false",
                },
              },
            ],
          },
        },
      ],
    };
    expect(decode({ run })).toStrictEqual({ run });
    const invalid = {
      step_id: "pick",
      kind: "choose",
      evidence: { evaluations: [{ branch_id: "a", evaluation }] },
    };
    expect(() => decode({ run: { ...run, executions: [invalid] } })).toThrow(
      "Inconsistent Automation date and time evidence."
    );
  });

  it.each([
    ["05", -14_400],
    ["06", -18_000],
  ])("preserves repeated local minutes at %s:30 UTC", (hour, offset) => {
    const decision = {
      snapshot: { id: leaf.id, kind: leaf.kind, months: [11] },
      evaluation: {
        evaluated_at: `2026-11-01T${hour}:30:00Z`,
        result: "true",
        nodes: [
          { ...node, local_time: "2026-11-01T01:30", offset_seconds: offset },
        ],
      },
    };
    const response = { run: { condition_decision: decision } };
    expect(decode(response)).toStrictEqual(response);
  });
});
