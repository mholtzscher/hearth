import { describe, expect, it } from "vitest";

import { graphForkChain, graphForkWidth } from "./graph-fork";
import type { GraphForkSide } from "./graph-fork";
import {
  columnLanes,
  graphLaneCap,
  graphLaneColumnMax,
  laneLevel,
  mergeChains,
  noChain,
} from "./graph-lanes";
import type { GraphChain } from "./graph-lanes";

type Side = Pick<GraphForkSide, "items" | "rejoins" | "maxWidth">;

const steps = [{ id: "step", content: null }];
const empty: Side = { items: [] };

/**
 * A check with Steps on its first side holding `inner` (the chain inside
 * those Steps) and `width` (what they ask for), plus `others` more sides.
 */
const check = (
  inner: { chain: GraphChain; width: number },
  others: readonly Side[] = [empty]
) => {
  const sides: Side[] = [{ items: steps, maxWidth: inner.width }, ...others];
  return {
    chain: graphForkChain(sides, inner.chain),
    // A side holding this fork asks for its width and 12px on each side.
    width: graphForkWidth(sides) + 24,
  };
};
const plain = { chain: noChain, width: 340 };

describe("a column's lanes", () => {
  it("has none without a one-sided check", () => {
    expect(columnLanes(mergeChains([]))).toBeUndefined();
    // An If with Else: both sides have Steps, so it stacks under a rail.
    const withElse = check(plain, [{ items: steps }]);
    expect(withElse.chain).toStrictEqual(noChain);
    expect(columnLanes(withElse.chain)).toBeUndefined();
  });

  it("takes one lane for an If without Else", () => {
    const { chain } = check(plain);
    // Side by side it needs its 340px side and two 176px tracks, with the
    // side keeping 240px: 240 / (340 / 692).
    expect(chain.depth).toBe(1);
    expect(chain.need[0]).toBeCloseTo((240 * 692) / 340);
    expect(columnLanes(chain)).toStrictEqual({
      lanes: 1,
      wideAt: (240 * 692) / 340,
    });
  });

  it("takes two lanes for one If without Else inside another", () => {
    const inner = check(plain);
    const { chain } = check(inner);
    expect(chain.depth).toBe(2);
    // The outer check side by side: its side asks for the inner fork's 692px
    // and 24px, beside two 176px tracks; the narrower track is half of 352px.
    expect(chain.need[0]).toBeCloseTo((240 * 1068) / 352);
    // The inner check side by side: its own need and the side's padding, as a
    // share of the outer fork.
    expect(chain.need[1]).toBeCloseTo((((240 * 692) / 340 + 24) * 1068) / 716);
    expect(columnLanes(chain)?.lanes).toBe(2);
  });

  it("starts a new column in a side of any other check", () => {
    const inner = check(plain);
    // An If with Else whose Yes holds an If without Else: the If with Else
    // adds nothing to its own column, and its side's line takes one lane.
    const withElse = check(inner, [{ items: steps }]);
    expect(withElse.chain).toStrictEqual(noChain);
    expect(columnLanes(inner.chain)?.lanes).toBe(1);
    expect(mergeChains([withElse.chain, check(plain).chain]).depth).toBe(1);
  });

  it("stops at the cap, where a deeper check stacks", () => {
    const deepest = check(check(check(check(plain))));
    expect(deepest.chain.depth).toBe(graphLaneCap);
    expect(deepest.chain.need).toHaveLength(graphLaneCap);
    expect(laneLevel(graphLaneCap)).toBe(graphLaneCap);
    expect(laneLevel(graphLaneCap + 1)).toBeUndefined();
  });

  it("gives lanes only to a narrow column", () => {
    const { chain } = check(check(check(plain)));
    expect(chain.need.at(-1)).toBeGreaterThan(graphLaneColumnMax);
    expect(columnLanes(chain)?.wideAt).toBe(graphLaneColumnMax);
  });
});
