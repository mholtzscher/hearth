import { describe, expect, it } from "vitest";

import { readAutomationDocument } from "../document";
import { describeAutomationGraph, sideRejoins } from "./graph-model";
import type { GraphFork, GraphItem, GraphSequence } from "./graph-model";

const child = "aut_01920000-0000-7000-8000-000000000002";
const destination = "ndst_01920000-0000-7000-8000-000000000003";
const fingerprint = `sha256-v1:${"0".repeat(64)}`;
const command = (id: string) =>
  `{"id":"${id}","kind":"command","entity_id":"ent_lamp","operation":"set","parameters":{"value":true}}`;
const expression = (id: string) =>
  `{"id":"${id}","kind":"expression","expr":"vars.quiet"}`;
const state = (id: string) =>
  `{"id":"${id}","kind":"entity_state","entity_id":"ent_lamp","value_pointer":"","operator":"eq","operand":false}`;
const ifStep = (id: string, then: string[], otherwise?: string[]) =>
  `{"id":"${id}","kind":"if","conditions":${expression(`${id}-condition`)},"then":[${then.join(",")}]${otherwise ? `,"else":[${otherwise.join(",")}]` : ""}}`;
const chooseStep = (
  id: string,
  branches: [string, string[]][],
  fallback?: string[]
) =>
  `{"id":"${id}","kind":"choose","branches":[${branches
    .map(
      ([branch, steps]) =>
        `{"id":"${branch}","conditions":${expression(`${branch}-condition`)},"steps":[${steps.join(",")}]}`
    )
    .join(",")}]${fallback ? `,"default":[${fallback.join(",")}]` : ""}}`;
const cron = `{"id":"evening","kind":"cron","expression":"0 18 * * *"}`;
const button = `{"id":"button","kind":"entity_event","entity_id":"ent_button","event_name":"pressed"}`;

const graphOf = (
  steps: string[],
  {
    triggers = [cron],
    conditions,
  }: { triggers?: string[]; conditions?: string } = {}
) =>
  describeAutomationGraph(
    readAutomationDocument(
      `{"name":"Example","enabled":true,"triggers":[${triggers.join(",")}]${conditions ? `,"conditions":${conditions}` : ""},"steps":[${steps.join(",")}]}`
    ).definition
  );

/** Every node and side id in the order a reader walks the graph. */
const walk = (items: GraphSequence): string[] =>
  items.flatMap((item: GraphItem) =>
    item.type === "fork"
      ? [
          item.id,
          ...item.sides.flatMap((side) => [side.id, ...walk(side.sequence)]),
        ]
      : [item.id]
  );
const forkAt = (items: GraphSequence | undefined, index: number): GraphFork => {
  const found = items?.[index];
  if (found?.type !== "fork") {
    throw new Error(`No fork at ${index}`);
  }
  return found;
};

describe(describeAutomationGraph, () => {
  it("gives every linear Step kind one node keyed by its Step id", () => {
    const graph = graphOf([
      command("switch"),
      `{"id":"wait","kind":"delay","duration_ms":60000}`,
      `{"id":"notify","kind":"notification","destination_id":"${destination}","title":"Hallway","message":"On"}`,
      `{"id":"call","kind":"function","adapter_id":"example","function_key":"recall","contract_fingerprint":"${fingerprint}","arguments":{}}`,
      `{"id":"child","kind":"sub_automation","automation_id":"${child}"}`,
      `{"id":"remember","kind":"set_variables","assignments":{"quiet":true}}`,
      `{"id":"read","kind":"read_state","entity_id":"ent_lamp","value_pointer":""}`,
    ]);
    expect(
      graph.sequence.map((item) => [
        item.type,
        item.id,
        item.type === "step" ? item.step.kind : undefined,
      ])
    ).toStrictEqual([
      ["start", "#start", undefined],
      ["step", "switch", "command"],
      ["step", "wait", "delay"],
      ["step", "notify", "notification"],
      ["step", "call", "function"],
      ["step", "child", "sub_automation"],
      ["step", "remember", "set_variables"],
      ["step", "read", "read_state"],
      ["end", "#end", undefined],
    ]);
    expect(graph.sequence[5]).toMatchObject({
      step: { automation_id: child },
      path: ["steps", 4],
    });
  });

  it("starts manual-only Automations from one node with no Triggers", () => {
    expect(
      graphOf([command("switch")], { triggers: [] }).sequence[0]
    ).toStrictEqual({ type: "start", id: "#start", triggers: [] });
  });

  it("keeps several Triggers on the one start node, in order", () => {
    const [start] = graphOf([command("switch")], {
      triggers: [cron, button],
    }).sequence;
    expect(start).toMatchObject({
      type: "start",
      id: "#start",
      triggers: [
        { trigger: { id: "evening", kind: "cron" }, path: ["triggers", 0] },
        {
          trigger: { id: "button", kind: "entity_event" },
          path: ["triggers", 1],
        },
      ],
    });
  });

  it("gates on admission Conditions with a passing side and a stopping side", () => {
    const graph = graphOf([command("switch")], { conditions: state("power") });
    const gate = forkAt(graph.sequence, 1);
    expect(gate.check).toMatchObject({
      type: "admission",
      condition: { id: "power", kind: "entity_state" },
      path: ["conditions"],
    });
    expect(gate.sides).toStrictEqual([
      { id: "#admission/pass", kind: "pass", sequence: [] },
      {
        id: "#admission/skip",
        kind: "skip",
        sequence: [{ type: "stop", id: "#skip" }],
      },
    ]);
    expect(gate.sides.map(sideRejoins)).toStrictEqual([true, false]);
    expect(graph.sequence[2]?.id).toBe("switch");
  });

  it("goes straight from the start to the Steps without admission Conditions", () => {
    expect(
      graphOf([command("switch")]).sequence.map((item) => item.type)
    ).toStrictEqual(["start", "step", "end"]);
  });

  it("draws If as then and else sides, with an empty else when it is absent", () => {
    const fork = forkAt(
      graphOf([ifStep("route", [command("dim")], [command("bright")])])
        .sequence,
      1
    );
    expect(fork.check).toMatchObject({ type: "if", path: ["steps", 0] });
    expect(
      fork.sides.map((side) => [side.id, side.kind, walk(side.sequence)])
    ).toStrictEqual([
      ["route/then", "then", ["dim"]],
      ["route/else", "else", ["bright"]],
    ]);
    expect(fork.sides[1]?.sequence[0]).toMatchObject({
      path: ["steps", 0, "else", 0],
    });

    const withoutElse = graphOf([
      ifStep("route", [command("dim")]),
      command("after"),
    ]);
    expect(forkAt(withoutElse.sequence, 1).sides[1]).toStrictEqual({
      id: "route/else",
      kind: "else",
      sequence: [],
    });
    expect(withoutElse.sequence[2]?.id).toBe("after");
  });

  it("draws Choose as one side per branch in order, then the default", () => {
    const branches: [string, string[]][] = ["morning", "evening", "night"].map(
      (id) => [id, [command(`${id}-step`)]]
    );
    const fork = forkAt(
      graphOf([chooseStep("pick", branches, [command("fallback")])]).sequence,
      1
    );
    expect(fork.sides.map((side) => side.id)).toStrictEqual([
      "pick/branch/morning",
      "pick/branch/evening",
      "pick/branch/night",
      "pick/default",
    ]);
    expect(fork.sides[1]).toMatchObject({
      kind: "branch",
      index: 1,
      condition: { id: "evening-condition", kind: "expression" },
      path: ["steps", 0, "branches", 1, "conditions"],
    });
    expect(walk(fork.sides[3]?.sequence ?? [])).toStrictEqual(["fallback"]);

    const withoutDefault = forkAt(
      graphOf([chooseStep("pick", branches)]).sequence,
      1
    );
    expect(withoutDefault.sides).toHaveLength(4);
    expect(withoutDefault.sides[3]).toStrictEqual({
      id: "pick/default",
      kind: "default",
      sequence: [],
    });
  });

  it("nests forks three deep and rejoins each after its sides", () => {
    const graph = graphOf([
      ifStep("outer", [
        chooseStep("middle", [
          [
            "only",
            [ifStep("inner", [command("deepest")]), command("after-inner")],
          ],
        ]),
        command("after-middle"),
      ]),
      command("after-outer"),
    ]);
    const middle = forkAt(forkAt(graph.sequence, 1).sides[0]?.sequence, 0);
    const inner = forkAt(middle.sides[0]?.sequence, 0);
    expect(inner.check).toMatchObject({
      type: "if",
      path: ["steps", 0, "then", 0, "branches", 0, "steps", 0],
    });
    expect(inner.sides[0]?.sequence[0]).toMatchObject({
      id: "deepest",
      path: ["steps", 0, "then", 0, "branches", 0, "steps", 0, "then", 0],
    });
    expect(walk(graph.sequence)).toStrictEqual([
      "#start",
      "outer",
      "outer/then",
      "middle",
      "middle/branch/only",
      "inner",
      "inner/then",
      "deepest",
      "inner/else",
      "after-inner",
      "middle/default",
      "after-middle",
      "outer/else",
      "after-outer",
      "#end",
    ]);
  });

  it("gives unique ids in execution order that stay the same across calls", () => {
    const steps = [
      command("first"),
      ifStep(
        "route",
        [command("then-step")],
        [
          chooseStep(
            "pick",
            [["route", [command("branch-step")]]],
            [command("default-step")]
          ),
        ]
      ),
    ];
    const ids = walk(
      graphOf(steps, { conditions: state("admission") }).sequence
    );
    expect(new Set(ids).size).toBe(ids.length);
    expect(
      walk(graphOf(steps, { conditions: state("admission") }).sequence)
    ).toStrictEqual(ids);
    expect(ids).toStrictEqual([
      "#start",
      "#admission",
      "#admission/pass",
      "#admission/skip",
      "#skip",
      "first",
      "route",
      "route/then",
      "then-step",
      "route/else",
      "pick",
      "pick/branch/route",
      "branch-step",
      "pick/default",
      "default-step",
      "#end",
    ]);
  });
});
