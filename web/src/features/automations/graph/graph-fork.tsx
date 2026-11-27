import { useId } from "react";
import type { CSSProperties, ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { GraphNode } from "./graph-node";
import type { GraphNodeState } from "./graph-node";
import { GraphSequence } from "./graph-sequence";
import type { GraphPathTaken, GraphSequenceItem } from "./graph-sequence";

export interface GraphForkSide {
  /** The side id; unique within the graph. */
  id: string;
  /** The side's label in words, such as "Yes" or "No: carry on". */
  label: ReactNode;
  /** The side's own sequence; an empty side draws only its label and line. */
  items: readonly GraphSequenceItem[];
  /** False for a side that ends the Automation: it draws no line back. */
  rejoins?: boolean;
  /** Recorded on the side as `data-taken`. */
  taken?: GraphPathTaken;
  /**
   * The widest this side grows beside its siblings, in px. A side holding a
   * fork asks for that fork's width (`graphForkWidth`) so the inner fork can
   * keep its own sides side by side.
   */
  maxWidth?: number;
  /** The node id of the end an empty, non-rejoining side stands for, such as `#skip`. */
  endNodeId?: string;
}

interface GraphForkProps {
  /** The check's kind label, such as "Check" or "Only if". */
  label: ReactNode;
  /** The check itself, in words. */
  check: ReactNode;
  /** The Step id of the branching Step, or `#admission`. */
  nodeId?: string;
  state?: GraphNodeState;
  /** Two or more sides in definition order. */
  sides: readonly GraphForkSide[];
}

/**
 * A side's default maximum width: a 280px node, the side's 12px padding on
 * each side, and room for a two-line side label beside a neighbour. Sides at
 * this width sit about a node apart around the line they leave.
 */
export const graphSideWidth = 340;
const sideWidth = (side: Pick<GraphForkSide, "maxWidth">) =>
  side.maxWidth ?? graphSideWidth;
/** The width a bypass (an empty side beside a filled one) asks for when sizing a parent side. */
const bypassWidth = 176;
/**
 * The bypass track and its mirror, which keeps the filled sides centered on
 * the line: 176px for a short label such as "Otherwise: carry on", never more
 * than a quarter of the fork so a filled side keeps its room near the
 * stacking threshold.
 */
const bypassTrack = "minmax(min(11rem,25%),1fr)";

type Layout = "gate" | "bypass" | "columns";

/**
 * How the sides are arranged. A gate (the admission check) carries on down the
 * line and ends its other sides in a stub; a bypass puts one trailing empty
 * side beside the filled ones; everything else takes one column per side.
 */
const layoutOf = (
  sides: readonly Pick<GraphForkSide, "items" | "rejoins">[]
): Layout => {
  const [first, ...rest] = sides;
  const empty = (side: Pick<GraphForkSide, "items">) => side.items.length === 0;
  if (
    first &&
    empty(first) &&
    first.rejoins !== false &&
    rest.length > 0 &&
    rest.every((side) => empty(side) && side.rejoins === false)
  ) {
    return "gate";
  }
  const last = sides.at(-1);
  if (
    sides.length >= 2 &&
    last &&
    empty(last) &&
    last.rejoins !== false &&
    sides.slice(0, -1).every((side) => !empty(side) && side.rejoins !== false)
  ) {
    return "bypass";
  }
  return "columns";
};

/** The width a fork's sides ask for side by side, for sizing the side that holds it. */
export const graphForkWidth = (
  sides: readonly Pick<GraphForkSide, "items" | "rejoins" | "maxWidth">[]
): number => {
  switch (layoutOf(sides)) {
    case "gate": {
      return graphSideWidth;
    }
    case "bypass": {
      return (
        sides.slice(0, -1).reduce((total, side) => total + sideWidth(side), 0) +
        2 * bypassWidth
      );
    }
    default: {
      return sides.reduce((total, side) => total + sideWidth(side), 0);
    }
  }
};

type Position = "first" | "trunk" | "middle" | "last";
type RejoinPosition = Position | "through" | "only";

const split: Record<Position, string> = {
  first: "left-1/2 right-0 rounded-tl-md border-t border-l",
  trunk: "left-1/2 right-0 border-t border-l",
  middle:
    "inset-x-0 border-t before:absolute before:inset-y-0 before:left-1/2 before:w-px before:bg-gray-5",
  last: "left-0 right-[calc(50%-1px)] rounded-tr-md border-t border-r",
};
const rejoin: Record<RejoinPosition, string> = {
  first: "left-1/2 right-0 rounded-bl-md border-b border-l",
  trunk: "left-1/2 right-0 border-b border-l",
  middle:
    "inset-x-0 border-b before:absolute before:inset-y-0 before:left-1/2 before:w-px before:bg-gray-5",
  through: "inset-x-0 border-b",
  last: "left-0 right-[calc(50%-1px)] rounded-br-md border-b border-r",
  only: "left-1/2 w-px bg-gray-5",
};

/** A line from this point down, on the center of its box. */
const drop = "hidden w-px self-start ml-[50%] bg-gray-5";

const splitPosition = (
  index: number,
  count: number,
  layout: Layout
): Position => {
  if (layout === "bypass" && count === 2 && index === 0) {
    // One filled side sits on the line itself; the bypass branches off it.
    return "trunk";
  }
  if (index === 0) {
    return "first";
  }
  return index === count - 1 ? "last" : "middle";
};

const rejoinPosition = (
  index: number,
  first: number,
  last: number,
  rejoins: boolean,
  trunk: boolean
): RejoinPosition | undefined => {
  if (index < first || index > last) {
    return undefined;
  }
  if (first === last) {
    return "only";
  }
  if (index === first) {
    return trunk ? "trunk" : "first";
  }
  if (index === last) {
    return "last";
  }
  return rejoins ? "middle" : "through";
};

/**
 * The admission check: "Yes" carries on down the line and the other sides end
 * in a short stub. The labels overlap the connector band that the next item in
 * the sequence draws above itself (`GraphSequence`'s 24px top padding), so the
 * gate adds no height to the line; a label that wraps pushes the next item down
 * rather than covering it.
 */
const Gate = ({
  checkId,
  sides,
}: {
  checkId: string;
  sides: readonly GraphForkSide[];
}) => {
  const [carryOn, ...ends] = sides;
  return (
    <ol
      data-slot="graph-fork-sides"
      data-layout="gate"
      aria-labelledby={checkId}
      className="before:bg-gray-5 text-label text-muted-foreground relative m-0 -mb-6 grid min-h-6 w-full list-none grid-cols-2 content-center p-0 before:absolute before:inset-y-0 before:left-1/2 before:w-px"
    >
      <li
        data-slot="graph-fork-side"
        data-side-id={carryOn.id}
        data-rejoins="true"
        data-taken={carryOn.taken ?? "unknown"}
        className="col-start-1 row-start-1 min-w-0 pr-3 text-right"
      >
        {carryOn.label}
      </li>
      {ends.map((side) => (
        <li
          key={side.id}
          data-slot="graph-fork-side"
          data-side-id={side.id}
          data-node-id={side.endNodeId}
          data-rejoins="false"
          data-taken={side.taken ?? "unknown"}
          className="col-start-2 flex min-w-0 items-start gap-2"
        >
          <span
            aria-hidden="true"
            data-slot="graph-fork-stub"
            className="border-gray-5 before:bg-gray-5 relative mt-1.5 h-2 w-5 shrink-0 border-r before:absolute before:inset-x-0 before:top-1/2 before:h-px"
          />
          {side.label}
        </li>
      ))}
    </ol>
  );
};

/**
 * A check followed by its labelled sides, which rejoin the line below it.
 *
 * Every connector is a border or a pseudo-element sized by CSS. The sides sit
 * side by side while each column keeps at least 240px, about 28 characters of
 * Label text beside its neighbours; narrower, they stack under one rail. Side
 * by side, each side is at most `maxWidth` wide and the group is centered on
 * the line it leaves; a trailing empty side is a bypass only as wide as its
 * label, beside a filled side that stays on the line.
 *
 * The decision is a container query on the `graph-fork-frame` slot, a box one
 * column wide (the fork's width divided by `--graph-columns`) that its body
 * overflows back to the fork's full width. One 240px query therefore holds for
 * any number of sides, and each nested fork decides on its own column.
 */
export const GraphFork = ({
  label,
  check,
  nodeId,
  state,
  sides,
}: GraphForkProps) => {
  const checkId = useId();
  const sideIds = useId();
  const layout = layoutOf(sides);
  const node = (
    <GraphNode
      id={checkId}
      kind="check"
      label={label}
      nodeId={nodeId}
      state={state}
    >
      {check}
    </GraphNode>
  );
  if (layout === "gate") {
    return (
      <div
        data-slot="graph-fork"
        data-fork-id={nodeId}
        className="flex w-full flex-col items-center"
      >
        {node}
        <Gate checkId={checkId} sides={sides} />
      </div>
    );
  }
  const filled = layout === "bypass" ? sides.slice(0, -1) : sides;
  const tracks = filled
    .map((side) => `minmax(0,${sideWidth(side)}px)`)
    .join(" ");
  const rejoining = sides.flatMap((side, index) =>
    side.rejoins === false ? [] : [index]
  );
  const firstRejoin = rejoining[0] ?? -1;
  const lastRejoin = rejoining.at(-1) ?? -1;
  const trunk = layout === "bypass" && sides.length === 2;
  return (
    <div
      data-slot="graph-fork"
      data-fork-id={nodeId}
      className="flex w-full flex-col items-center"
      style={
        {
          "--graph-columns": sides.length,
          "--graph-tracks":
            layout === "bypass"
              ? `${bypassTrack} ${tracks} ${bypassTrack}`
              : tracks,
        } as CSSProperties
      }
    >
      {node}
      <span
        aria-hidden="true"
        data-slot="graph-fork-stem"
        className="bg-gray-5 ml-[50%] h-3 w-px self-start"
      />
      <div
        data-slot="graph-fork-frame"
        className="@container/fork w-[calc(100%/var(--graph-columns))] self-start"
      >
        <div
          data-slot="graph-fork-body"
          className="relative w-[calc(100%*var(--graph-columns))]"
        >
          <span
            aria-hidden="true"
            data-slot="graph-fork-rail"
            className="border-gray-5 absolute inset-y-0 left-0 w-[calc(50%+1px)] rounded-l-md border-y border-l @min-[240px]/fork:hidden"
          />
          <ol
            data-slot="graph-fork-sides"
            data-layout={layout}
            aria-labelledby={checkId}
            className="m-0 flex list-none flex-col gap-4 p-0 py-4 @min-[240px]/fork:grid @min-[240px]/fork:grid-cols-[var(--graph-tracks)] @min-[240px]/fork:justify-center @min-[240px]/fork:gap-0 @min-[240px]/fork:py-0"
          >
            {sides.map((side, index) => {
              const rejoins = side.rejoins !== false;
              const bypass = layout === "bypass" && index === sides.length - 1;
              const labelId = `${sideIds}-${index}`;
              const rejoinAt = rejoinPosition(
                index,
                firstRejoin,
                lastRejoin,
                rejoins,
                trunk
              );
              return (
                <li
                  key={side.id}
                  data-slot="graph-fork-side"
                  data-side-id={side.id}
                  data-rejoins={rejoins}
                  data-bypass={bypass || undefined}
                  data-node-id={side.endNodeId}
                  data-taken={side.taken ?? "unknown"}
                  className={cn(
                    "relative flex min-w-0 flex-col pl-6 @min-[240px]/fork:px-3 @min-[240px]/fork:py-3",
                    layout === "bypass" &&
                      index === 0 &&
                      "@min-[240px]/fork:col-start-2",
                    bypass &&
                      "@min-[240px]/fork:w-fit @min-[240px]/fork:max-w-full @min-[240px]/fork:justify-self-start"
                  )}
                >
                  <span
                    aria-hidden="true"
                    data-slot="graph-fork-split"
                    className={cn(
                      "border-gray-5 absolute top-0 hidden h-3 @min-[240px]/fork:block",
                      split[splitPosition(index, sides.length, layout)]
                    )}
                  />
                  <p
                    id={labelId}
                    data-slot="graph-fork-side-label"
                    className="text-label text-muted-foreground before:bg-gray-5 relative m-0 before:absolute before:top-[10px] before:-left-6 before:h-px before:w-4 @min-[240px]/fork:text-center @min-[240px]/fork:before:hidden"
                  >
                    {side.label}
                  </p>
                  {side.items.length > 0 && (
                    <>
                      <span
                        aria-hidden="true"
                        className={cn(drop, "h-3 @min-[240px]/fork:block")}
                      />
                      <GraphSequence
                        items={side.items}
                        labelledBy={labelId}
                        className="mt-3 @min-[240px]/fork:mt-0"
                      />
                      {rejoins && (
                        <span
                          aria-hidden="true"
                          data-slot="graph-fork-return"
                          className="border-gray-5 -ml-6 h-3 w-[calc(50%+1.5rem+1px)] self-start rounded-br-md border-r border-b @min-[240px]/fork:hidden"
                        />
                      )}
                    </>
                  )}
                  {rejoins && (
                    <span
                      aria-hidden="true"
                      data-slot="graph-fork-tail"
                      className={cn(
                        drop,
                        "min-h-3 flex-1 @min-[240px]/fork:block"
                      )}
                    />
                  )}
                  {rejoinAt && (
                    <span
                      aria-hidden="true"
                      data-slot="graph-fork-rejoin"
                      className={cn(
                        "border-gray-5 absolute bottom-0 hidden h-3 @min-[240px]/fork:block",
                        rejoin[rejoinAt]
                      )}
                    />
                  )}
                </li>
              );
            })}
          </ol>
        </div>
      </div>
    </div>
  );
};
