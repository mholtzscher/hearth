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
        height: 56 + node.data.definition.triggers.length * 22,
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
