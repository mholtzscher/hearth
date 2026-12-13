// @vitest-environment node
import { describe, expect, it } from "vitest";

import * as basics from "../../../../.storybook/automation-basics-fixtures";
import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import type { AutomationDocument } from "../document";
import { layoutFlow } from "./flow-layout";
import type { Size } from "./flow-layout";
import { describeFlow } from "./flow-model";
import type { FlowModel } from "./flow-model";

const isDocument = (value: unknown): value is AutomationDocument =>
  typeof value === "object" &&
  value !== null &&
  "source" in value &&
  "definition" in value;

const fixtures: [string, AutomationDocument][] = [
  ["Hallway", hallwayDocument],
  ["Porch", porchDocument],
  ["Goodnight", goodnightDocument],
  ...Object.entries(basics).filter(
    (entry): entry is [string, AutomationDocument] => isDocument(entry[1])
  ),
];

/** The sizes cards take before the browser measures them, as the canvas starts. */
const boxes = (model: FlowModel) => {
  const positions = layoutFlow(model, new Map<string, Size>());
  const sizes = new Map<string, Size>();
  for (const node of model.nodes) {
    const { kind } = node.data;
    let size: Size = { width: 280, height: 66 };
    if (kind === "join") {
      size = { width: 10, height: 10 };
    } else if (kind === "noop") {
      size = { width: 180, height: 52 };
    } else if (kind === "stop" || kind === "end") {
      size = { width: 140, height: 34 };
    } else if (kind === "start" && node.data.kind === "start") {
      size = {
        width: 280,
        height: node.data.trigger ? 78 : 56,
      };
    }
    sizes.set(node.id, size);
  }
  return new Map(
    model.nodes.map((node) => {
      const at = positions.get(node.id);
      const size = sizes.get(node.id);
      if (!at || !size) {
        throw new Error(`${node.id} was not placed`);
      }
      return [node.id, { ...at, ...size }] as const;
    })
  );
};

const overlap = (
  a: { x: number; y: number; width: number; height: number },
  b: { x: number; y: number; width: number; height: number }
) =>
  a.x < b.x + b.width &&
  b.x < a.x + a.width &&
  a.y < b.y + b.height &&
  b.y < a.y + a.height;

describe("flow layout", () => {
  it.each(fixtures)(
    "places no two cards of %s on top of each other",
    (_, document) => {
      const placed = [...boxes(describeFlow(document.definition))];
      for (const [index, [id, box]] of placed.entries()) {
        for (const [otherId, other] of placed.slice(index + 1)) {
          expect(overlap(box, other), `${id} overlaps ${otherId}`).toBeFalsy();
        }
      }
    }
  );

  it.each(fixtures)(
    "draws a check's sides in definition order in %s",
    (_, document) => {
      const model = describeFlow(document.definition);
      const placed = boxes(model);
      for (const node of model.nodes) {
        if (node.data.kind !== "check") {
          continue;
        }
        const sides = model.edges
          .filter((edge) => edge.source === node.id)
          .map((edge) => placed.get(edge.target)?.x ?? 0);
        expect(sides).toStrictEqual([...sides].toSorted((a, b) => a - b));
      }
    }
  );

  it.each(fixtures)(
    "keeps every side of %s above the point where it rejoins",
    (_, document) => {
      const model = describeFlow(document.definition);
      const placed = boxes(model);
      for (const edge of model.edges) {
        const target = model.nodes.find((node) => node.id === edge.target);
        if (target?.data.kind !== "join") {
          continue;
        }
        const source = placed.get(edge.source);
        const join = placed.get(edge.target);
        if (!source || !join) {
          throw new Error(`${edge.id} is missing a box`);
        }
        // The line turns 22px above the join, so every side must end above that.
        expect(source.y + source.height).toBeLessThan(join.y - 22);
      }
    }
  );

  it("keeps manual and single starts directly above admission", () => {
    const { definition } = hallwayDocument;
    for (const triggers of [[], definition.triggers.slice(0, 1)]) {
      const model = describeFlow({ ...definition, triggers });
      const starts = model.nodes.filter((node) => node.data.kind === "start");
      expect(starts.map(({ id }) => id)).toStrictEqual(["#start"]);
      const [{ data }] = starts;
      expect(data.kind === "start" && data.trigger).toBe(triggers[0]);
      expect(model.edges).toContainEqual(
        expect.objectContaining({ source: "#start", target: "#admission" })
      );
    }
  });

  it("keeps trigger identities stable in definition order", () => {
    const { definition } = goodnightDocument;
    const model = describeFlow(definition);
    const starts = model.nodes.filter((node) => node.data.kind === "start");
    expect(
      starts.map(({ data }) => data.kind === "start" && data.trigger)
    ).toStrictEqual(definition.triggers);
    const ids = starts.map(({ id }) => id);
    expect(new Set(ids).size).toBe(2);
    const reversed = describeFlow({
      ...definition,
      triggers: definition.triggers.toReversed(),
    });
    expect(
      reversed.nodes
        .filter((node) => node.data.kind === "start")
        .map(({ id }) => id)
    ).toStrictEqual(ids.toReversed());
  });

  it("joins trigger paths before admission without extra inserts", () => {
    const model = describeFlow(goodnightDocument.definition);
    const ids = model.nodes
      .filter((node) => node.data.kind === "start")
      .map(({ id }) => id);
    const incoming = model.edges.filter((edge) => ids.includes(edge.source));
    const join = incoming[0].target;
    expect(incoming.map((edge) => edge.source)).toStrictEqual(ids);
    for (const edge of incoming) {
      expect(edge.target).toBe(join);
      expect(edge.insert).toBeUndefined();
      expect(edge.run).toStrictEqual({ into: "#admission" });
    }
    expect(model.edges.filter((edge) => edge.source === join)).toMatchObject([
      { target: "#admission", run: { into: "#admission" } },
    ]);
  });

  it("places the trigger join below the tallest card", () => {
    const model = describeFlow(goodnightDocument.definition);
    const ids = model.nodes
      .filter((node) => node.data.kind === "start")
      .map(({ id }) => id);
    const incoming = model.edges.find((edge) => edge.source === ids[0]);
    if (!incoming) {
      throw new Error("Missing trigger edge");
    }
    const positions = layoutFlow(
      model,
      new Map([
        [ids[0], { width: 310, height: 160 }],
        [ids[1], { width: 220, height: 72 }],
      ])
    );
    expect(positions.get(ids[0])?.y).toBe(positions.get(ids[1])?.y);
    expect(positions.get(ids[0])?.x).toBeLessThan(
      (positions.get(ids[1])?.x ?? 0) - 310
    );
    expect(positions.get(incoming.target)?.y).toBeGreaterThan(160 + 22);
  });

  it("offers one shared first insertion without admission", () => {
    const model = describeFlow({
      ...porchDocument.definition,
      triggers: goodnightDocument.definition.triggers,
    });
    const first = model.edges.filter(
      ({ insert }) => insert?.path.length === 1 && insert.index === 0
    );
    expect(first).toHaveLength(1);
    const target = porchDocument.definition.steps[0].id;
    expect(first[0]).toMatchObject({
      target,
      insert: { path: ["steps"], index: 0 },
      run: { into: target },
    });
    expect(
      model.edges.filter((edge) => edge.target === first[0].source)
    ).toHaveLength(2);
  });

  it("reserves space for Choose conditions and keeps their paths", () => {
    const { definition } = goodnightDocument;
    const step = definition.steps.find((item) => item.id === "heating");
    if (step?.kind !== "choose") {
      throw new Error("Missing heating choice");
    }
    const model = describeFlow({ ...definition, steps: [step] });
    const edges = model.edges.filter((edge) => edge.source === step.id);
    expect(edges.map((edge) => edge.label)).toStrictEqual([
      undefined,
      undefined,
      "Otherwise",
    ]);
    const measured = new Map<string, Size>([
      [step.id, { width: 280, height: 80 }],
    ]);
    for (const edge of edges) {
      measured.set(edge.target, { width: 160, height: 64 });
    }
    const positions = layoutFlow(model, measured);
    const check = positions.get(step.id);
    for (const [index, branch] of step.branches.entries()) {
      const edge = edges[index];
      expect(edge.branch).toStrictEqual({
        condition: branch.conditions,
        path: ["steps", 0, "branches", index, "conditions"],
      });
      expect(edge.run).toStrictEqual({ side: `heating/branch/${branch.id}` });
      const card = positions.get(edge.target);
      const next = positions.get(edges[index + 1].target);
      if (!(check && card && next)) {
        throw new Error("Missing choice position");
      }
      expect(card.y - (check.y + 80)).toBeGreaterThanOrEqual(120);
      expect(next.x - card.x).toBeGreaterThan(240);
    }
  });

  it("draws Yes before No and gives the Only if its dead end", () => {
    const model = describeFlow(porchDocument.definition);
    const placed = boxes(model);
    const yes = placed.get("porch-on");
    const no = placed.get("locked-up");
    expect(yes && no && yes.x < no.x).toBeTruthy();
    const hallway = describeFlow(hallwayDocument.definition);
    expect(hallway.nodes.map((node) => node.id)).toContain("#skip");
  });
});
