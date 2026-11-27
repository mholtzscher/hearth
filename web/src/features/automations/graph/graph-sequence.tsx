import type { ReactNode } from "react";

import { cn } from "../../../lib/utils";

/** The plan cannot know which way a Run goes; a run view marks the path it took. */
export type GraphPathTaken = "unknown";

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
    {items.map((item) => (
      <li
        key={item.id}
        data-slot="graph-sequence-item"
        data-taken={item.taken ?? "unknown"}
        className="before:bg-gray-5 relative flex flex-col items-center pt-6 before:absolute before:top-0 before:left-1/2 before:h-6 before:w-px first:pt-0 first:before:hidden"
      >
        {item.content}
      </li>
    ))}
  </ol>
);
