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
  /** The side's label in words, such as "Then · true". */
  label: ReactNode;
  /** The side's own sequence; an empty side draws only its label and line. */
  items: readonly GraphSequenceItem[];
  /** False for a side that ends the Automation: it draws no line back. */
  rejoins?: boolean;
  /** Recorded on the side as "data-taken". */
  taken?: GraphPathTaken;
}

interface GraphForkProps {
  /** The check's kind label, such as "Check" or "Only if". */
  label: ReactNode;
  /** The check itself, in the read view's wording. */
  check: ReactNode;
  /** The Step id of the branching Step, or "#admission". */
  nodeId?: string;
  state?: GraphNodeState;
  /** Two or more sides in definition order. */
  sides: readonly GraphForkSide[];
}

type SplitPosition = "first" | "trunk" | "middle" | "last";
type RejoinPosition = "first" | "middle" | "through" | "last" | "only";

const split: Record<SplitPosition, string> = {
  first: "left-1/2 right-0 rounded-tl-md border-t border-l",
  trunk: "left-1/2 right-0 border-t border-l",
  middle:
    "inset-x-0 border-t before:absolute before:inset-y-0 before:left-1/2 before:w-px before:bg-gray-5",
  last: "left-0 right-[calc(50%-1px)] rounded-tr-md border-t border-r",
};
const rejoin: Record<RejoinPosition, string> = {
  first: "left-1/2 right-0 rounded-bl-md border-b border-l",
  middle:
    "inset-x-0 border-b before:absolute before:inset-y-0 before:left-1/2 before:w-px before:bg-gray-5",
  through: "inset-x-0 border-b",
  last: "left-0 right-[calc(50%-1px)] rounded-br-md border-b border-r",
  only: "left-1/2 w-px bg-gray-5",
};

/** A line from this point down, on the center of its box. */
const drop = "hidden w-px self-start ml-[50%] bg-gray-5";

const rejoinPosition = (
  index: number,
  first: number,
  last: number,
  rejoins: boolean
): RejoinPosition | undefined => {
  if (index < first || index > last) {
    return undefined;
  }
  if (first === last) {
    return "only";
  }
  if (index === first) {
    return "first";
  }
  if (index === last) {
    return "last";
  }
  return rejoins ? "middle" : "through";
};

/**
 * A check followed by its labelled sides, which rejoin the line below it.
 *
 * Every connector is a border or a pseudo-element sized by CSS. The sides sit
 * side by side while each column keeps at least 240px, about 28 characters of
 * Label text beside its neighbours; narrower, they stack under one rail.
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
  const rejoining = sides.flatMap((side, index) =>
    side.rejoins === false ? [] : [index]
  );
  const firstRejoin = rejoining[0] ?? -1;
  const lastRejoin = rejoining.at(-1) ?? -1;
  // When only the first side carries on, as at the admission check, a leading
  // empty column keeps it on the line through the fork.
  const trunk = rejoining.length === 1 && firstRejoin === 0;
  const columns = sides.length + (trunk ? 1 : 0);
  return (
    <div
      data-slot="graph-fork"
      data-fork-id={nodeId}
      className="flex w-full flex-col items-center"
      style={{ "--graph-columns": columns } as CSSProperties}
    >
      <GraphNode
        id={checkId}
        kind="check"
        label={label}
        nodeId={nodeId}
        state={state}
      >
        {check}
      </GraphNode>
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
            aria-labelledby={checkId}
            className="m-0 flex list-none flex-col gap-4 p-0 py-4 @min-[240px]/fork:grid @min-[240px]/fork:grid-cols-[repeat(var(--graph-columns),minmax(0,1fr))] @min-[240px]/fork:gap-0 @min-[240px]/fork:py-0"
          >
            {sides.map((side, index) => {
              const rejoins = side.rejoins !== false;
              const labelId = `${sideIds}-${index}`;
              let splitAt: SplitPosition = "middle";
              if (index === 0) {
                splitAt = trunk ? "trunk" : "first";
              } else if (index === sides.length - 1) {
                splitAt = "last";
              }
              const rejoinAt = rejoinPosition(
                index,
                firstRejoin,
                lastRejoin,
                rejoins
              );
              return (
                <li
                  key={side.id}
                  data-slot="graph-fork-side"
                  data-side-id={side.id}
                  data-rejoins={rejoins}
                  data-taken={side.taken ?? "unknown"}
                  className={cn(
                    "relative flex min-w-0 flex-col pl-6 @min-[240px]/fork:px-3 @min-[240px]/fork:py-3",
                    trunk && index === 0 && "@min-[240px]/fork:col-start-2"
                  )}
                >
                  <span
                    aria-hidden="true"
                    data-slot="graph-fork-split"
                    className={cn(
                      "border-gray-5 absolute top-0 hidden h-3 @min-[240px]/fork:block",
                      split[splitAt]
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
