/**
 * Lanes: how a narrow column keeps a one-sided check's real fork.
 *
 * A check with Steps on one side only (an If without Else, a Choose whose only
 * other way is an empty Default) keeps its Steps on the main line; its empty
 * side is a line that goes around them. Side by side, that line takes a track
 * of its own. In a narrow column it runs down a lane in a gutter on the
 * column's right instead, one lane per level of such checks nested inside
 * each other, so the main line stays straight.
 *
 * A column is the graph's own line or one side of a stacked check, each of
 * which starts a line of its own. Its chain is the run of one-sided checks
 * inside it, each sitting in the last one's Steps.
 */

/**
 * Lanes per column. Two 20px lanes leave a 240px card, the narrowest a side
 * keeps side by side, in the narrowest phone graph: 320px less the page's
 * 20px padding on each side. A deeper check stacks as before.
 */
export const graphLaneCap = 2;

/** Each lane's width in px. */
export const graphLaneWidth = 20;

/**
 * A column decides by a probe this many px wider than the column less the
 * width its chain needs side by side; `lane:` in the stylesheet matches a
 * probe narrower than this. It exceeds any width a chain needs.
 */
export const graphColumnProbe = 10_000;

/**
 * Lanes are for narrow columns: a phone's graph, or a stacked side in one. A
 * column this wide or wider keeps today's tracks or stacked rail even when its
 * chain does not fit side by side, where a lane would sit far from its cards.
 */
export const graphLaneColumnMax = 640;

/** Room a side side by side keeps around its Steps: 12px on each side. */
const sidePadding = 24;

/** The narrowest a side may be and still sit beside its siblings. */
const sideMinimum = 240;

export interface GraphChain {
  /** How many one-sided checks sit inside each other, up to the cap. */
  depth: number;
  /**
   * `need[k]`: the width the column needs for its first `k + 1` levels of
   * one-sided checks to sit side by side. It never falls as `k` grows.
   */
  need: readonly number[];
}

export const noChain: GraphChain = { depth: 0, need: [] };

/** A sequence's chain: the deepest and widest of its items' chains. */
export const mergeChains = (chains: readonly GraphChain[]): GraphChain => {
  const depth = Math.max(0, ...chains.map((chain) => chain.depth));
  return {
    depth,
    need: Array.from({ length: depth }, (_, level) =>
      Math.max(0, ...chains.map((chain) => chain.need[level] ?? 0))
    ),
  };
};

/** The geometry of a one-sided check side by side, as `GraphFork` draws it. */
export interface OneSidedFork {
  /** The narrowest track's share of the fork's width. */
  share: number;
  /** The width the fork asks for side by side, in px. */
  total: number;
  /** The width the side with Steps asks for, in px. */
  filled: number;
  /** The chain inside the side with Steps. */
  inner: GraphChain;
}

/**
 * The chain a one-sided check adds to the sequence it sits in. It sits side by
 * side once its narrowest track keeps 240px; each check inside it does once
 * its side's content is as wide as that check needs.
 */
export const oneSidedChain = ({
  share,
  total,
  filled,
  inner,
}: OneSidedFork): GraphChain => {
  const own = sideMinimum / share;
  const depth = Math.min(graphLaneCap, inner.depth + 1);
  return {
    depth,
    need: Array.from({ length: depth }, (_, level) => {
      const deeper = level === 0 ? undefined : inner.need[level - 1];
      return deeper === undefined
        ? own
        : Math.max(own, ((deeper + sidePadding) * total) / filled);
    }),
  };
};

/** A column's lanes and the width at which they give way to tracks. */
export interface GraphColumnLanes {
  lanes: number;
  /**
   * The column width, in px, from which lanes give way: where its whole chain
   * sits side by side, or `graphLaneColumnMax` when that is narrower.
   */
  wideAt: number;
}

/** The lanes a column with this chain reserves, or none. */
export const columnLanes = (
  chain: GraphChain
): GraphColumnLanes | undefined => {
  const wideAt = chain.need.at(-1);
  return chain.depth > 0 && wideAt !== undefined
    ? { lanes: chain.depth, wideAt: Math.min(wideAt, graphLaneColumnMax) }
    : undefined;
};

/**
 * The level a one-sided check directly in a sequence would have: 1 in a
 * column's own line, one more inside a lane check's Steps. Beyond the cap a
 * check keeps today's tracks or stacked rail, and its sides start columns.
 */
export const laneLevel = (level: number): number | undefined =>
  level <= graphLaneCap ? level : undefined;
