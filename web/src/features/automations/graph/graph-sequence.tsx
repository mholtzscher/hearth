import type { ReactNode } from "react";

import { cn } from "../../../lib/utils";

/**
 * Whether a Run went along a connector. A plan, and the parts a running Run
 * has not reached yet, are `unknown` and drawn neutrally.
 */
export type GraphPathTaken = "unknown" | "taken" | "not-taken";

/** Connector colors: the afterglow orange for the path taken, quieter than neutral for the path not taken. */
export const pathLine: Record<GraphPathTaken, string> = {
  unknown: "bg-gray-5",
  taken: "bg-orange",
  "not-taken": "bg-gray-4",
};
export const pathBorder: Record<GraphPathTaken, string> = {
  unknown: "border-gray-5",
  taken: "border-orange",
  "not-taken": "border-gray-4",
};
const pathBefore: Record<GraphPathTaken, string> = {
  unknown: "before:bg-gray-5",
  taken: "before:bg-orange",
  "not-taken": "before:bg-gray-4",
};

export interface GraphSequenceItem {
  /** The node or fork id; unique within the graph. */
  id: string;
  /** A `GraphNode` or `GraphFork`. */
  content: ReactNode;
  /** Recorded on the connector into this item as `data-taken`. */
  taken?: GraphPathTaken;
}

/**
 * Items in execution order, joined top to bottom by 1px connectors. Each
 * connector is the item's own top padding, drawn by a pseudo-element, so the
 * drawing needs no measurement. The first item has none: a fork side or the
 * graph supplies what leads into it.
 */
export const GraphSequence = ({
  items,
  labelledBy,
  className,
}: {
  items: readonly GraphSequenceItem[];
  /** The id of the element that names this sequence, such as a side label. */
  labelledBy?: string;
  className?: string;
}) => (
  <ol
    data-slot="graph-sequence"
    aria-labelledby={labelledBy}
    className={cn("m-0 flex list-none flex-col p-0", className)}
  >
    {items.map((item) => {
      const taken = item.taken ?? "unknown";
      return (
        <li
          key={item.id}
          data-slot="graph-sequence-item"
          data-taken={taken}
          className={cn(
            "relative flex flex-col items-center pt-6 before:absolute before:top-0 before:left-1/2 before:h-6 before:w-px first:pt-0 first:before:hidden",
            pathBefore[taken]
          )}
        >
          {item.content}
        </li>
      );
    })}
  </ol>
);
