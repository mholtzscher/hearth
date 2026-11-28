import { useId } from "react";
import type { CSSProperties, ReactNode } from "react";

import { cn } from "../../../lib/utils";
import {
  graphColumnProbe,
  graphLaneWidth,
  noChain,
  oneSidedChain,
} from "./graph-lanes";
import type { GraphChain, GraphColumnLanes } from "./graph-lanes";
import { GraphNode, nodeNameIds } from "./graph-node";
import type {
  GraphNodeDetails,
  GraphNodeState,
  GraphNodeStatus,
} from "./graph-node";
import { GraphSequence, pathBorder, pathLine } from "./graph-sequence";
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
   * Whether the path left this side for the line below the fork; defaults to
   * `taken`. A Run that stopped inside a side took it without leaving it.
   */
  exit?: GraphPathTaken;
  /**
   * The widest this side grows beside its siblings, in px. A side holding a
   * fork asks for that fork's width (`graphForkWidth`) so the inner fork can
   * keep its own sides side by side.
   */
  maxWidth?: number;
  /** The node id of the end an empty, non-rejoining side stands for, such as `#skip`. */
  endNodeId?: string;
  /**
   * The lanes this side's own line reserves when the fork stacks; a stacked
   * side starts a column of its own (`GraphColumn`).
   */
  column?: GraphColumnLanes;
}

interface GraphForkProps {
  /** The check's kind label, such as "Check" or "Only if". */
  label: ReactNode;
  /** The check itself, in words. */
  check: ReactNode;
  /** The Step id of the branching Step, or `#admission`. */
  nodeId?: string;
  state?: GraphNodeState;
  /** The check's one line in a Run: its answer. */
  status?: GraphNodeStatus;
  /** The check's outcome for assistive technology when it shows no line. */
  outcome?: string;
  /** Run details the check card opens. */
  details?: GraphNodeDetails;
  /** A control on the check card, such as Summary's Fold. */
  action?: ReactNode;
  /** Two or more sides in definition order. */
  sides: readonly GraphForkSide[];
  /**
   * This one-sided check's level in its column's chain (`graph-lanes.ts`). In
   * a narrow column it keeps its fork and its empty side runs down that lane.
   */
  lane?: number;
}

/**
 * A side's default maximum width: a 280px node, the side's 12px padding on
 * each side, and room for a two-line side label beside a neighbour. Sides at
 * this width sit about a node apart around the line they leave.
 */
export const graphSideWidth = 340;
const sideWidth = (side: Pick<GraphForkSide, "maxWidth">) =>
  side.maxWidth ?? graphSideWidth;
/**
 * The track a bypass (an empty side beside filled ones) and its mirror take:
 * room for a short label such as "Otherwise: carry on". The mirror keeps the
 * filled sides centered on the line.
 */
const bypassWidth = 176;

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

type SizedSide = Pick<GraphForkSide, "items" | "rejoins" | "maxWidth">;

/** The width a fork's sides ask for side by side, for sizing the side that holds it. */
export const graphForkWidth = (sides: readonly SizedSide[]): number => {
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

/**
 * Side by side, the track weights in px (a bypass and its mirror around the
 * filled sides), their sum, and the narrowest filled side's share of it, or
 * half a bypass's when that is narrower.
 */
const tracksOf = (sides: readonly SizedSide[]) => {
  const bypass = layoutOf(sides) === "bypass";
  const filled = bypass ? sides.slice(0, -1) : sides;
  const weights = bypass
    ? [bypassWidth, ...filled.map(sideWidth), bypassWidth]
    : sides.map(sideWidth);
  const total = weights.reduce((sum, weight) => sum + weight, 0);
  const share =
    Math.min(...filled.map(sideWidth), ...(bypass ? [2 * bypassWidth] : [])) /
    total;
  return { weights, total, share };
};

/** A bypass beside one filled side: the check that lanes can draw. */
const isOneSided = (sides: readonly SizedSide[]) =>
  sides.length === 2 && layoutOf(sides) === "bypass";

/**
 * The chain a fork adds to the sequence it sits in: a one-sided check's own
 * and the chain inside its Steps. Every other fork's sides start columns.
 */
export const graphForkChain = (
  sides: readonly SizedSide[],
  inner: GraphChain
): GraphChain => {
  const [filled] = sides;
  if (!(filled && isOneSided(sides))) {
    return noChain;
  }
  const { total, share } = tracksOf(sides);
  return oneSidedChain({ share, total, filled: sideWidth(filled), inner });
};

/**
 * A line that starts a column: the graph's own, or a stacked side's. It
 * reserves a gutter for its lanes on the right while its chain does not fit
 * side by side, and the lane checks in it draw there.
 *
 * The decision is a container query on the `graph-column` slot, a probe that
 * reaches `graphColumnProbe` px to the left of the column less the width its
 * chain needs, so it is narrower than `graphColumnProbe` exactly while the
 * column is narrower than that width. Its body takes the column's own box
 * back; both offsets are whole pixels, so the body is exactly the column. A
 * side of a fork that sits side by side needs nothing, so it never draws lanes.
 */
export const GraphColumn = ({
  lanes,
  nested = false,
  className,
  children,
}: {
  lanes: GraphColumnLanes;
  /** A stacked side's column, inside its fork's frame. */
  nested?: boolean;
  className?: string;
  children: ReactNode;
}) => (
  <div
    data-slot="graph-column"
    data-lanes={lanes.lanes}
    className={cn(
      "@container/column pointer-events-none ml-[calc(var(--graph-column-need)-var(--graph-column-probe))] [--graph-column-need:var(--graph-column-wide-at)]",
      nested && "@min-[240px]/fork:[--graph-column-need:0px]",
      className
    )}
    style={
      {
        "--graph-column-probe": `${graphColumnProbe}px`,
        "--graph-column-wide-at": `${Math.min(graphColumnProbe, Math.ceil(lanes.wideAt))}px`,
        "--graph-lanes": lanes.lanes,
        "--graph-lane-width": `${graphLaneWidth}px`,
      } as CSSProperties
    }
  >
    <div className="lane:pr-[calc(var(--graph-lanes)*var(--graph-lane-width))] pointer-events-auto ml-[calc(var(--graph-column-probe)-var(--graph-column-need))]">
      {children}
    </div>
  </div>
);

type Position = "first" | "trunk" | "middle" | "last";
type RejoinPosition = Position | "through" | "only";

/** Each piece's geometry; `pieceColor` adds its color from whether its side was taken. */
const split: Record<Position, string> = {
  first: "left-1/2 right-0 rounded-tl-md border-t border-l",
  trunk: "left-1/2 right-0 border-t border-l",
  middle:
    "inset-x-0 border-t before:absolute before:inset-y-0 before:left-1/2 before:w-px",
  last: "left-0 right-[calc(50%-1px)] rounded-tr-md border-t border-r",
};
const rejoin: Record<RejoinPosition, string> = {
  first: "left-1/2 right-0 rounded-bl-md border-b border-l",
  trunk: "left-1/2 right-0 border-b border-l",
  middle:
    "inset-x-0 border-b before:absolute before:inset-y-0 before:left-1/2 before:w-px",
  through: "inset-x-0 border-b",
  last: "left-0 right-[calc(50%-1px)] rounded-br-md border-b border-r",
  only: "left-1/2 w-px",
};
const dropLeft: Record<GraphPathTaken, string> = {
  unknown: "border-l-gray-5",
  taken: "border-l-orange",
  "not-taken": "border-l-gray-4",
};
const dropRight: Record<GraphPathTaken, string> = {
  unknown: "border-r-gray-5",
  taken: "border-r-orange",
  "not-taken": "border-r-gray-4",
};
/** Where an elbow turns, by the bar's edge and the side's end of it. */
const corner = {
  top: {
    first: "-top-px -left-px rounded-tl-md border-t border-l",
    last: "-top-px -right-px rounded-tr-md border-t border-r",
  },
  bottom: {
    first: "-bottom-px -left-px rounded-bl-md border-b border-l",
    last: "-bottom-px -right-px rounded-br-md border-b border-r",
  },
};

/**
 * A taken elbow's corner. Sides differ in width, so the line a fork leaves can
 * fall inside an end side's track: that side's bar is shared like any other,
 * and only its drop and this corner belong to the side.
 */
const PathCorner = ({
  edge,
  position,
}: {
  edge: "top" | "bottom";
  position: RejoinPosition;
}) =>
  (position === "first" || position === "last") && (
    <span
      data-slot="graph-fork-path"
      className={cn("border-orange absolute size-2", corner[edge][position])}
    />
  );

/**
 * A piece's color. Every bar is shared, so a piece's bar takes the bar's color
 * and only its drop takes the side's; the path overlay draws the taken stretch
 * of the bar.
 */
const pieceColor = (
  position: RejoinPosition,
  taken: GraphPathTaken,
  bar: GraphPathTaken
) => {
  switch (position) {
    case "first":
    case "trunk": {
      return cn(pathBorder[bar], dropLeft[taken]);
    }
    case "last": {
      return cn(pathBorder[bar], dropRight[taken]);
    }
    case "middle": {
      return cn(
        pathBorder[bar],
        {
          unknown: "before:bg-gray-5",
          taken: "before:bg-orange",
          "not-taken": "before:bg-gray-4",
        }[taken]
      );
    }
    case "through": {
      return pathBorder[bar];
    }
    case "only": {
      return pathLine[taken];
    }
    default: {
      return "";
    }
  }
};

/** A line from this point down, on the center of its box. */
const drop = "hidden w-px self-start ml-[50%]";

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

/** The stem and stacked rail lead to every side: taken if any side was. */
const leading = (sides: readonly GraphForkSide[]): GraphPathTaken => {
  const paths = sides.map((side) => side.taken ?? "unknown");
  if (paths.includes("taken")) {
    return "taken";
  }
  return paths.every((path) => path === "not-taken") ? "not-taken" : "unknown";
};

/** Words that tell assistive technology which way a Run went; the drawing shows it in color. */
const takenWords: Record<GraphPathTaken, string | undefined> = {
  unknown: undefined,
  taken: "Taken",
  "not-taken": "Not taken",
};
const TakenWords = ({ taken }: { taken: GraphPathTaken }) =>
  takenWords[taken] && <span className="sr-only">{takenWords[taken]}: </span>;

/**
 * The admission check: "Yes" carries on down the line and the other sides end
 * in a short stub. The labels overlap the connector band that the next item in
 * the sequence draws above itself (`GraphSequence`'s 24px top padding), so the
 * gate adds no height to the line; a label that wraps pushes the next item down
 * rather than covering it.
 */
const Gate = ({
  name,
  sides,
}: {
  /** The ids that name the check, which also name its sides. */
  name: string;
  sides: readonly GraphForkSide[];
}) => {
  const [carryOn, ...ends] = sides;
  const carryOnTaken = carryOn.taken ?? "unknown";
  return (
    <ol
      data-slot="graph-fork-sides"
      data-layout="gate"
      aria-labelledby={name}
      className={cn(
        "text-label text-muted-foreground relative m-0 -mb-6 grid min-h-6 w-full list-none grid-cols-2 content-center p-0 before:absolute before:inset-y-0 before:left-1/2 before:w-px",
        {
          unknown: "before:bg-gray-5",
          taken: "before:bg-orange",
          "not-taken": "before:bg-gray-4",
        }[carryOnTaken]
      )}
    >
      <li
        data-slot="graph-fork-side"
        data-side-id={carryOn.id}
        data-rejoins="true"
        data-taken={carryOnTaken}
        className="col-start-1 row-start-1 min-w-0 pr-3 text-right"
      >
        <TakenWords taken={carryOnTaken} />
        {carryOn.label}
      </li>
      {ends.map((side) => {
        const taken = side.taken ?? "unknown";
        return (
          <li
            key={side.id}
            data-slot="graph-fork-side"
            data-side-id={side.id}
            data-node-id={side.endNodeId}
            data-rejoins="false"
            data-taken={taken}
            className="col-start-2 flex min-w-0 items-start gap-2"
          >
            <span
              aria-hidden="true"
              data-slot="graph-fork-stub"
              className={cn(
                "relative mt-1.5 h-2 w-5 shrink-0 border-r before:absolute before:inset-x-0 before:top-1/2 before:h-px",
                pathBorder[taken],
                {
                  unknown: "before:bg-gray-5",
                  taken: "before:bg-orange",
                  "not-taken": "before:bg-gray-4",
                }[taken]
              )}
            />
            <span>
              <TakenWords taken={taken} />
              {side.label}
            </span>
          </li>
        );
      })}
    </ol>
  );
};

/** An elbow's rounded corner: the overlay stops short of it so the curve stays clean. */
const elbowRadius = 8;

/**
 * The orange stretch of a shared bar, from the fork's center to a taken side's
 * center. Track weights fix each side's center as a fraction of the sides'
 * box, so this is placed by CSS alone.
 */
const PathBar = ({
  center,
  trim,
  edge,
}: {
  /** The side's center as a fraction of the sides' box. */
  center: number;
  /** Pixels to stop short at the side's end, for an elbow. */
  trim: number;
  edge: "top" | "bottom";
}) => {
  if (Math.abs(center - 0.5) < 1e-9) {
    return null;
  }
  const from = Math.min(center, 0.5) * 100;
  const span = Math.abs(center - 0.5) * 100;
  const left = center < 0.5 ? `calc(${from}% + ${trim}px)` : `${from}%`;
  return (
    <span
      aria-hidden="true"
      data-slot="graph-fork-path"
      className={cn(
        "bg-orange absolute left-[var(--path-left)] hidden h-px w-[var(--path-width)] @min-[240px]/fork:block",
        edge === "top" ? "top-0" : "bottom-0"
      )}
      style={
        {
          "--path-left": left,
          "--path-width": `calc(${span}% + ${1 - trim}px)`,
        } as CSSProperties
      }
    />
  );
};

/**
 * A check followed by its labelled sides, which rejoin the line below it.
 *
 * Every connector is a border or a pseudo-element sized by CSS. Side by side,
 * the sides share the width in proportion to the width each asks for, up to
 * their sum, centered on the line they leave; a trailing empty side is a
 * bypass beside the filled sides, which keep the line. Below 240px for the
 * narrowest filled side (or 120px for a bypass), they stack under one rail.
 * A lane check (`lane`), with Steps on one side only, instead keeps its fork in
 * a narrow column (`GraphColumn`): its Steps stay on the line and its empty
 * side runs down its lane in the column's gutter.
 *
 * The decision is a container query on the `graph-fork-frame` slot, a box as
 * wide as that narrowest side's share of the fork (`--graph-share`) that its
 * body overflows back to the fork's full width. Each nested fork decides on
 * its own width. Because the shares are fixed, each side's center is a known
 * fraction, so a Run's path along the shared bars is drawn without measuring.
 */
export const GraphFork = ({
  label,
  check,
  nodeId,
  state,
  status,
  outcome,
  details,
  action,
  sides,
  lane,
}: GraphForkProps) => {
  const checkId = useId();
  const sideIds = useId();
  const names = nodeNameIds(checkId);
  const sidesName = [
    label ? names.label : undefined,
    names.text,
    status ? names.status : undefined,
  ]
    .filter(Boolean)
    .join(" ");
  const layout = layoutOf(sides);
  const node = (
    <GraphNode
      id={checkId}
      kind="check"
      label={label}
      nodeId={nodeId}
      state={state}
      status={status}
      outcome={outcome}
      details={details}
      action={action}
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
        <Gate name={sidesName} sides={sides} />
      </div>
    );
  }
  const bypass = layout === "bypass";
  // Side by side only while each filled side keeps 240px and a bypass half that.
  const { weights, total, share } = tracksOf(sides);
  const tracks = weights.map((weight) => `minmax(0,${weight}fr)`).join(" ");
  // Each side's center as a fraction of the sides' box.
  // A bypass layout shifts filled sides one track right of the mirror.
  const columnOf = (index: number) => {
    if (!bypass) {
      return index;
    }
    return index === sides.length - 1 ? weights.length - 1 : index + 1;
  };
  const centers = sides.map((_, index) => {
    const column = columnOf(index);
    const before = weights
      .slice(0, column)
      .reduce((sum, weight) => sum + weight, 0);
    return (before + weights[column] / 2) / total;
  });
  const rejoining = sides.flatMap((side, index) =>
    side.rejoins === false ? [] : [index]
  );
  const firstRejoin = rejoining[0] ?? -1;
  const lastRejoin = rejoining.at(-1) ?? -1;
  const trunk = bypass && sides.length === 2;
  // In a narrow column a lane check keeps its fork; `lane:` styles only it.
  const lanes = lane !== undefined && trunk;
  const inLane = (classes: string) => (lanes ? classes : undefined);
  const stem = leading(sides);
  // Shared bars are quiet once a Run settles every side; the overlay draws the taken stretch.
  const bar: GraphPathTaken = sides.some(
    (side) => (side.taken ?? "unknown") === "unknown"
  )
    ? "unknown"
    : "not-taken";
  return (
    <div
      data-slot="graph-fork"
      data-fork-id={nodeId}
      className="flex w-full flex-col items-center"
      style={
        {
          "--graph-share": share,
          "--graph-tracks": tracks,
          "--graph-span": `${total}px`,
          ...(lanes ? { "--graph-lane-level": lane } : {}),
        } as CSSProperties
      }
    >
      {node}
      <span
        aria-hidden="true"
        data-slot="graph-fork-stem"
        data-taken={stem}
        className={cn("ml-[50%] h-3 w-px self-start", pathLine[stem])}
      />
      <div
        data-slot="graph-fork-frame"
        className={cn(
          "@container/fork w-[calc(100%*var(--graph-share))] self-start",
          // A lane check's frame stops answering its sides' queries, so they start from
          // the stacked styles: the next frame out has stacked, or there is none.
          inLane("lane:[container-type:normal]")
        )}
      >
        <div
          data-slot="graph-fork-body"
          className="relative w-[calc(100%/var(--graph-share))]"
        >
          <span
            aria-hidden="true"
            data-slot="graph-fork-rail"
            data-taken={stem}
            className={cn(
              "absolute inset-y-0 left-0 w-[calc(50%+1px)] rounded-l-md border-y border-l @min-[240px]/fork:hidden",
              pathBorder[stem],
              inLane("lane:hidden")
            )}
          />
          <div className="relative w-full @min-[240px]/fork:mx-auto @min-[240px]/fork:max-w-[var(--graph-span)]">
            <ol
              data-slot="graph-fork-sides"
              data-layout={layout}
              aria-labelledby={sidesName}
              className={cn(
                "m-0 flex list-none flex-col gap-4 p-0 py-4 @min-[240px]/fork:grid @min-[240px]/fork:grid-cols-[var(--graph-tracks)] @min-[240px]/fork:gap-0 @min-[240px]/fork:py-0",
                // Labels share the first row, either side of the line; the Steps take the second.
                inLane(
                  "lane:grid lane:grid-cols-2 lane:grid-rows-[auto_1fr] lane:gap-0 lane:py-0"
                )
              )}
            >
              {sides.map((side, index) => {
                const rejoins = side.rejoins !== false;
                const isBypass = bypass && index === sides.length - 1;
                const taken = side.taken ?? "unknown";
                const exit = side.exit ?? taken;
                const labelId = `${sideIds}-${index}`;
                const splitAt = splitPosition(index, sides.length, layout);
                const rejoinAt = rejoinPosition(
                  index,
                  firstRejoin,
                  lastRejoin,
                  rejoins,
                  trunk
                );
                const sequenceClass = cn(
                  "mt-3 @min-[240px]/fork:mt-0",
                  inLane("lane:mt-0")
                );
                const back = rejoins && (
                  <span
                    aria-hidden="true"
                    data-slot="graph-fork-return"
                    className={cn(
                      "-ml-6 block h-3 w-[calc(50%+1.5rem+1px)] self-start rounded-br-md border-r border-b @min-[240px]/fork:hidden",
                      pathBorder[exit],
                      inLane("lane:hidden")
                    )}
                  />
                );
                return (
                  <li
                    key={side.id}
                    data-slot="graph-fork-side"
                    data-side-id={side.id}
                    data-rejoins={rejoins}
                    data-bypass={isBypass || undefined}
                    data-node-id={side.endNodeId}
                    data-taken={taken}
                    className={cn(
                      "relative flex min-w-0 flex-col pl-6 @min-[240px]/fork:px-3 @min-[240px]/fork:py-3",
                      bypass && index === 0 && "@min-[240px]/fork:col-start-2",
                      isBypass
                        ? inLane(
                            "lane:static lane:[grid-area:1/2/2/3] lane:pl-3"
                          )
                        : inLane(
                            "lane:grid lane:grid-cols-2 lane:grid-rows-subgrid lane:pl-0 lane:[grid-area:1/1/3/3]"
                          )
                    )}
                  >
                    <span
                      aria-hidden="true"
                      data-slot="graph-fork-split"
                      className={cn(
                        "absolute top-0 hidden h-3 @min-[240px]/fork:block",
                        split[splitAt],
                        pieceColor(splitAt, taken, bar)
                      )}
                    >
                      {taken === "taken" && (
                        <PathCorner edge="top" position={splitAt} />
                      )}
                    </span>
                    <p
                      id={labelId}
                      data-slot="graph-fork-side-label"
                      className={cn(
                        "text-label text-muted-foreground relative m-0 before:absolute before:top-[10px] before:-left-6 before:h-px before:w-4 @min-[240px]/fork:text-center @min-[240px]/fork:before:hidden",
                        {
                          unknown: "before:bg-gray-5",
                          taken: "before:bg-orange",
                          "not-taken": "before:bg-gray-4",
                        }[taken],
                        inLane("lane:pt-2 lane:before:hidden"),
                        // Beside the line, as the admission check's "Yes" is; the line runs past it.
                        !isBypass &&
                          inLane(
                            cn(
                              "lane:[grid-area:1/1/2/2] lane:pr-3 lane:text-right lane:after:absolute lane:after:inset-y-0 lane:after:left-full lane:after:w-px",
                              {
                                unknown: "lane:after:bg-gray-5",
                                taken: "lane:after:bg-orange",
                                "not-taken": "lane:after:bg-gray-4",
                              }[taken]
                            )
                          )
                      )}
                    >
                      <TakenWords taken={taken} />
                      {side.label}
                    </p>
                    {lanes && isBypass && (
                      <span
                        aria-hidden="true"
                        data-slot="graph-fork-lane"
                        className={cn(
                          "lane:block absolute inset-y-0 hidden rounded-r-md border-y border-r",
                          // Its lane's center: the outermost check takes the outermost lane.
                          "right-[calc((var(--graph-lane-level)_-_var(--graph-lanes)_-_0.5)_*_var(--graph-lane-width))]",
                          // A lane the Run did not take stops beside the line, so the path stays whole.
                          taken === "not-taken"
                            ? "left-[calc(50%+1px)]"
                            : "left-1/2",
                          pathBorder[taken]
                        )}
                      />
                    )}
                    {side.items.length > 0 ? (
                      // A box only for a lane check, whose Steps take the second row.
                      <div
                        className={cn(
                          "contents",
                          inLane(
                            "lane:flex lane:flex-col lane:[grid-area:2/1/3/3]"
                          )
                        )}
                      >
                        <span
                          aria-hidden="true"
                          className={cn(
                            drop,
                            "h-3 @min-[240px]/fork:block",
                            pathLine[taken],
                            inLane("lane:block")
                          )}
                        />
                        {side.column ? (
                          // A stacked side starts a column; its return meets that line's center.
                          <GraphColumn
                            lanes={side.column}
                            nested
                            className={sequenceClass}
                          >
                            <GraphSequence
                              items={side.items}
                              labelledBy={labelId}
                            />
                            {back}
                          </GraphColumn>
                        ) : (
                          <>
                            <GraphSequence
                              items={side.items}
                              labelledBy={labelId}
                              className={sequenceClass}
                            />
                            {back}
                          </>
                        )}
                        {rejoins && (
                          <span
                            aria-hidden="true"
                            data-slot="graph-fork-tail"
                            className={cn(
                              drop,
                              "min-h-3 flex-1 @min-[240px]/fork:block",
                              pathLine[exit],
                              inLane("lane:block")
                            )}
                          />
                        )}
                      </div>
                    ) : (
                      rejoins && (
                        <span
                          aria-hidden="true"
                          data-slot="graph-fork-tail"
                          className={cn(
                            drop,
                            "min-h-3 flex-1 @min-[240px]/fork:block",
                            pathLine[exit]
                          )}
                        />
                      )
                    )}
                    {rejoinAt && (
                      <span
                        aria-hidden="true"
                        data-slot="graph-fork-rejoin"
                        className={cn(
                          "absolute bottom-0 hidden h-3 @min-[240px]/fork:block",
                          rejoin[rejoinAt],
                          pieceColor(rejoinAt, exit, bar)
                        )}
                      >
                        {exit === "taken" && (
                          <PathCorner edge="bottom" position={rejoinAt} />
                        )}
                      </span>
                    )}
                  </li>
                );
              })}
            </ol>
            {sides.map((side, index) => {
              if (side.taken !== "taken") {
                return null;
              }
              const splitAt = splitPosition(index, sides.length, layout);
              const elbow = splitAt === "first" || splitAt === "last";
              const rejoinAt = rejoinPosition(
                index,
                firstRejoin,
                lastRejoin,
                true,
                trunk
              );
              const rejoinElbow = rejoinAt === "first" || rejoinAt === "last";
              return (
                <span key={side.id} className="contents">
                  <PathBar
                    center={centers[index]}
                    trim={elbow ? elbowRadius : 0}
                    edge="top"
                  />
                  {side.rejoins !== false &&
                    (side.exit ?? "taken") === "taken" && (
                      <PathBar
                        center={centers[index]}
                        trim={rejoinElbow ? elbowRadius : 0}
                        edge="bottom"
                      />
                    )}
                </span>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
};
